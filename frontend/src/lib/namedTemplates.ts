import { childNodesOf, isKnownNodeType, storedTemplateFields, type AssetRef, type DesignFile, type Node, type StoredTemplateField, type TemplateBindingKind } from "@hc/schema";
import { hasAgentEdit, markAgentEdit } from "@hc/editops";

export { storedTemplateFields };

export function templateNodeMap(file: DesignFile): Map<string, Node> {
  const out = new Map<string, Node>();
  function visit(node: Node) {
    out.set(node.id, node);
    childNodesOf(node).forEach(visit);
  }
  file.pages.forEach((page) => page.children.forEach(visit));
  return out;
}

export function templateBindingKind(node: Node | undefined): TemplateBindingKind | undefined {
  if (!node || !isKnownNodeType(node.type)) return undefined;
  if (node.type === "text" || node.type === "image") return node.type;
  return (node as { fills?: { type: string }[] }).fills?.some((fill) => fill.type === "image") ? "image" : "properties";
}

export function templateBindingConflict(
  field: StoredTemplateField,
  fields: Iterable<StoredTemplateField>,
  nodes: ReadonlyMap<string, Node>,
): "overlap" | "incompatible" | undefined {
  const name = field.variable;
  if (!name) return;
  const kind = templateBindingKind(nodes.get(field.nodeId));
  const aspect = kind === "image" ? (field.named ?? field).constraints?.aspect : undefined;
  for (const other of fields) {
    const otherName = other.variable;
    if (field.nodeId === other.nodeId || !otherName || !nodes.has(other.nodeId)) continue;
    if (name.startsWith(otherName + ".") || otherName.startsWith(name + ".")) return "overlap";
    if (name !== otherName) continue;
    const otherAspect = kind === "image" ? (other.named ?? other).constraints?.aspect : undefined;
    if (kind !== templateBindingKind(nodes.get(other.nodeId)) ||
      aspect !== undefined && otherAspect !== undefined && aspect !== otherAspect) return "incompatible";
  }
}

export function pruneTemplateBindings(file: DesignFile): StoredTemplateField[] | undefined {
  const fields = storedTemplateFields(file);
  if (!fields.some((field) => field.variable)) return undefined;
  const nodes = templateNodeMap(file);
  if (fields.every((field) => !field.variable || nodes.has(field.nodeId))) return undefined;
  return fields.flatMap((field) => {
    if (!field.variable || nodes.has(field.nodeId)) return [field];
    if (field.legacy === false) return [];
    const legacy = { ...field };
    delete legacy.variable;
    delete legacy.named;
    return [legacy];
  });
}

type Json = Record<string, unknown>;
type NamedReplayDiff = { id: string; before?: Json; after?: Json };
type NamedReplayOp = { op: "applyNamedTemplate"; bindings?: NamedReplayDiff[]; nodes?: NamedReplayDiff[]; assets?: NamedReplayDiff[] };

export function isNamedTemplateReplay(op: unknown): op is NamedReplayOp {
  return !!op && typeof op === "object" && (op as { op?: string }).op === "applyNamedTemplate";
}

function equal(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (!a || !b || typeof a !== "object" || typeof b !== "object" || Array.isArray(a) !== Array.isArray(b)) return false;
  const left = a as Json;
  const right = b as Json;
  const keys = Object.keys(left);
  return keys.length === Object.keys(right).length && keys.every((key) => Object.hasOwn(right, key) && equal(left[key], right[key]));
}

// The backend sends only validated binding or content changes, with their previous values.
// Check every target before applying any change so an offline editor preserves newer edits.
export function replayNamedTemplate(file: DesignFile, id: string, patch: NamedReplayOp) {
  if (hasAgentEdit(file, id)) return { status: "present" } as const;
  const fields = new Map(storedTemplateFields(file).map((field) => [field.nodeId, field]));
  const nodes = templateNodeMap(file);
  const assets = new Map((file.assets ?? []).map((asset) => [asset.id, asset]));
  const conflict = { status: "failed", error: "named template target changed" } as const;
  for (const binding of patch.bindings ?? []) {
    const current = fields.get(binding.id);
    if (!equal(current, binding.before) && !equal(current, binding.after)) return conflict;
    if (binding.after?.variable && (!nodes.has(binding.id) || nodes.get(binding.id)?.locked)) return conflict;
  }
  for (const asset of patch.assets ?? []) {
    const current = assets.get(asset.id);
    if (!equal(current, asset.before) && !equal(current, asset.after)) return conflict;
  }
  for (const change of patch.nodes ?? []) {
    const node = nodes.get(change.id);
    if (!node || node.locked) return conflict;
    const target = node as unknown as Json;
    const props = Object.entries(change.after ?? {});
    if (props.some(([key, value]) => !equal(target[key] ?? null, change.before?.[key]) && !equal(target[key] ?? null, value))) return conflict;
  }
  for (const binding of patch.bindings ?? []) {
    if (binding.after) fields.set(binding.id, binding.after as unknown as StoredTemplateField);
    else fields.delete(binding.id);
  }
  for (const binding of patch.bindings ?? []) {
    const field = fields.get(binding.id);
    if (field && templateBindingConflict(field, fields.values(), nodes)) return conflict;
  }
  if (patch.bindings?.length) file.meta = { ...file.meta, brandEditableFields: [...fields.values()] };
  for (const asset of patch.assets ?? []) {
    if (asset.after) assets.set(asset.id, asset.after as unknown as AssetRef);
  }
  if (patch.assets?.length) file.assets = [...assets.values()];
  for (const change of patch.nodes ?? []) {
    const target = nodes.get(change.id) as unknown as Json;
    for (const [key, value] of Object.entries(change.after ?? {})) {
      if (value === null) delete target[key];
      else target[key] = value;
    }
  }
  markAgentEdit(file, id);
  return { status: "applied" } as const;
}
