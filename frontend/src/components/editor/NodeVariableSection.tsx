import { useEffect, useId, useState } from "react";
import type { DesignFile, NamedTemplateOptions, Node } from "@hc/schema";
import type { NamedTemplateCapabilities, NamedTemplateField } from "@hc/sdk";
import { oc } from "@/lib/sdk";
import { tr } from "@/lib/i18n";
import { storedTemplateFields, templateBindingKind } from "@/lib/namedTemplates";
import { useEditor } from "@/store/editor";

const exampleVariable = "main.title";
const inputClass = "w-full rounded-md border border-neutral-200 bg-surface px-2 py-1.5 text-sm focus:border-brand-400 disabled:opacity-60";

export function NodeVariableSection({ node, file, locked }: { node: Node; file: DesignFile; locked: boolean }) {
  const id = useId();
  const [capabilities, setCapabilities] = useState<NamedTemplateCapabilities>();
  const [savedFields, setSavedFields] = useState<NamedTemplateField[]>([]);
  const [failed, setFailed] = useState(false);
  const designId = file.id;
  const kind = templateBindingKind(node);
  useEffect(() => {
    if (!kind || !designId) return;
    let active = true;
    void oc.namedTemplateCapabilities(designId).then((value) => {
      if (active) setCapabilities(value);
    }).catch(() => {
      if (active) setFailed(true);
    });
    void oc.namedTemplateFields("designs", designId).then(({ fields }) => {
      if (active) setSavedFields(fields);
    }).catch(() => {});
    return () => { active = false; };
  }, [designId, kind]);
  if (!kind) return null;
  const field = storedTemplateFields(file).find((field) => field.nodeId === node.id);
  const saved = savedFields.find((field) => field.nodeId === node.id);
  return (
    <VariableEditor
      key={node.id}
      inputId={id}
      nodeId={node.id}
      variable={field?.variable ?? ""}
      options={field?.named ?? field ?? {}}
      saved={saved}
      kind={kind}
      capabilities={capabilities}
      disabled={locked || !capabilities}
      failed={failed}
    />
  );
}

function VariableEditor({ inputId, nodeId, variable, options, saved, kind, capabilities, disabled, failed }: {
  inputId: string;
  nodeId: string;
  variable: string;
  options: NamedTemplateOptions;
  saved?: NamedTemplateField;
  kind: NonNullable<ReturnType<typeof templateBindingKind>>;
  capabilities?: NamedTemplateCapabilities;
  disabled: boolean;
  failed: boolean;
}) {
  const [draft, setDraft] = useState<string>();
  const [error, setError] = useState<string>();
  const [copied, setCopied] = useState<string>();
  const draftValue = draft ?? variable;
  const baseline = options.constraints;
  const paths = !variable ? [] : (
    (saved?.variable === variable && saved.kind === kind && saved.properties) ||
    capabilities?.kinds[kind].map(({ path }) => ({ path: `${variable}.${path}` })) || []
  );

  function commit(value: string, input: NamedTemplateOptions = options) {
    if (!capabilities || disabled) return;
    const constraints = kind === "properties" ? undefined : {
      required: input.constraints?.required,
      ...(kind === "text" ? { maxChars: input.constraints?.maxChars } : { aspect: input.constraints?.aspect }),
    };
    const failure = useEditor.getState().setTemplateVariable(nodeId, value, {
      label: input.label, hint: input.hint, constraints,
    }, capabilities);
    setError(failure);
    if (!failure) setDraft(undefined);
  }

  return (
    <section className="space-y-2 border-t border-neutral-200 px-3 py-3" aria-labelledby={`${inputId}-heading`}>
      <label id={`${inputId}-heading`} htmlFor={inputId} className="block text-xs font-semibold">{tr("editor.variable")}</label>
      <input
        id={inputId}
        className={inputClass}
        autoComplete="off"
        spellCheck={false}
        maxLength={160}
        placeholder={exampleVariable}
        value={draftValue}
        disabled={disabled}
        aria-invalid={Boolean(error)}
        aria-describedby={error || failed ? `${inputId}-error` : undefined}
        onChange={(e) => { setDraft(e.target.value); setError(undefined); }}
        onBlur={() => { if (draft !== undefined) commit(draftValue); }}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            e.currentTarget.blur();
          }
        }}
      />
      {(error || failed) && <p id={`${inputId}-error`} role="alert" className="text-xs text-red-700">{error ?? tr("editor.variable_unavailable")}</p>}
      <p className="text-xs text-neutral-500">{kind === "text" ? tr("editor.variable_kind_text") : kind === "image" ? tr("editor.variable_kind_image") : tr("editor.variable_kind_properties")}</p>
      {paths.length > 0 && (
        <details>
          <summary className="cursor-pointer text-xs">{tr("editor.variable_paths")}</summary>
          <ul className="space-y-1 py-1">
            {paths.map(({ path }) => (
              <li key={path}>
                <button type="button" className="break-all text-start text-xs underline" onClick={() => {
                  void navigator.clipboard?.writeText(path).then(() => setCopied(path)).catch(() => setCopied(undefined));
                }}>
                  {path}
                </button>
              </li>
            ))}
          </ul>
          <p role="status" className="sr-only">{copied && tr("editor.variable_copied", { path: copied })}</p>
        </details>
      )}
      {variable && (
        <details>
          <summary className="cursor-pointer text-xs">{tr("editor.variable_options")}</summary>
          <fieldset disabled={disabled} className="space-y-2 py-2">
            <label className="block text-xs">{tr("editor.variable_label")}
              <input className={inputClass} defaultValue={options.label ?? ""} onBlur={(e) => commit(variable, { ...options, label: e.target.value })} />
            </label>
            <label className="block text-xs">{tr("editor.variable_hint")}
              <input className={inputClass} defaultValue={options.hint ?? ""} onBlur={(e) => commit(variable, { ...options, hint: e.target.value })} />
            </label>
            {kind !== "properties" && (
              <>
                <label className="flex items-center gap-2 text-xs">
                  <input type="checkbox" checked={!!baseline?.required} onChange={(e) => commit(variable, { ...options, constraints: { ...baseline, required: e.target.checked } })} />
                  {tr("editor.variable_required")}
                </label>
                <label className="block text-xs">{kind === "text" ? tr("editor.variable_max_chars") : tr("editor.variable_aspect")}
                  <input
                    className={inputClass}
                    type="number"
                    min={kind === "text" ? "1" : "0"}
                    step={kind === "text" ? "1" : "any"}
                    defaultValue={kind === "text" ? baseline?.maxChars : baseline?.aspect}
                    onBlur={(e) => {
                      const key = kind === "text" ? "maxChars" : "aspect";
                      const value = e.target.value === "" && !e.target.validity.badInput ? undefined : e.target.valueAsNumber;
                      commit(variable, { ...options, constraints: { ...baseline, [key]: value } });
                    }}
                  />
                </label>
              </>
            )}
          </fieldset>
        </details>
      )}
    </section>
  );
}
