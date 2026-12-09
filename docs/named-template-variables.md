# PRD — HyCanvas Named Template Variables & JSON Schema

**Version:** 1.3\
**Status:** Proposed implementation\
**Target:** Existing HyCanvas Go backend, TypeScript editor and SDK

## 1. Objective

Assign one human-readable variable namespace to a selected node in the existing right-hand Properties panel (e.g. `main.title`). Automatically expose typed property paths such as `main.title.text`, `main.title.alt` and `main.title.interaction.url`. External applications discover bindings, retrieve JSON Schema and submit nested JSON without knowing node IDs.

Preserve the released `/api/v1` contract for legacy clients. Expose named bindings and property-level generation exclusively under `/api/v2`. Reuse existing template storage, fillable-field metadata, bulk merge, persistence and rendering services. No new tables, separate template engine, canvas overlay, or Handlebars interpolation. Whole-node text replacement remains the existing behavior; rich-text partial interpolation is out of scope.

## 2. Current implementation and required fixes

- Designs store descriptors in `.hyc` `meta.brandEditableFields`; custom templates store complete document JSON in PostgreSQL `templates.file`. Current merge accepts node-ID-keyed values for text/images.
- `templates/repository.go` projects `'[]'::jsonb` as `FillableFields` for database templates. For v2, read descriptors from `file.meta.brandEditableFields`; preserve and normalize built-in seed descriptors when copying. Keep v1's existing lookup behavior unchanged in this release (including its empty-array behavior for database-backed templates); any legacy bug fix must be reviewed separately.
- `templates/transform.go` regenerates page/node IDs and remaps connector attachments, but not editable-field IDs or navigation page IDs. Remap descriptors and internal navigation/link page references using the copy's ID map, including existing interactions that were not changed by the request. Semantic variables remain unchanged.
- Existing `ApplyFill` skips empty strings and replaces text using the first styled run. Keep legacy behavior; implement presence-aware named updates, including optional empty text. Color replacement is not implemented in the existing merge engine; do not generate color paths until a setter and validation exist.

## 3. Data model and generated property paths

Extend existing field DTOs in Go, TypeScript and SDK. Store one descriptor per named node in `meta.brandEditableFields` for designs and templates. Do not persist the generated paths or schema separately.

```typescript
interface FillableField {
  nodeId: string;      // read-only, internal
  variable?: string;   // editable base namespace, e.g. main.title
  legacy?: boolean;    // internal only; absent = existing legacy descriptor
  kind: "text" | "image" | "color" | "properties"; // fixed by server
  label: string;
  hint?: string;
  constraints?: {
    required?: boolean;
    maxChars?: number;
    aspect?: number;
  };
}
```

`properties` is a new named-only kind for nodes without a supported content binding (e.g. group, chart, shape). Existing legacy text/image/color descriptors keep their kind. The server derives the actual node type from the document, never from client input. The descriptor's kind is not a general node type; it denotes the content binding capability. Exclude all v2-only descriptors from legacy discovery and CSV/node-ID validation, even when their kind is text or image. Existing descriptors without `legacy` are treated as legacy registrations; newly assigned v2-only nodes are stored with `legacy: false`. This internal marker is not a public DTO field. A legacy registration and a named assignment may share one descriptor; v1 serializers expose only the original fields. Legacy metadata writes must preserve v2 assignments and must not overwrite the variable or its named constraints; if both versions edit a shared descriptor, keep legacy label/constraints distinct from v2 overrides as needed within that descriptor. Existing documents without `variable` remain valid.

### 3.1 Property registry (single source of truth)

Create a small versioned, allowlisted property registry in the existing merge package. Each entry defines suffix, applicable node types, JSON Schema fragment, validation and setter. Use this same registry for generated field discovery, schema and application. The editor displays generated paths returned by the backend; do not maintain a second independent registry in the UI.

| Generated suffix | JSON type | Applies to | Actual document target |
|---|---|---|---|
| `text` | string | text nodes | `content[].runs[].text` via existing text fill behavior |
| `image` | string | image nodes and supported image-fill bindings | `source.assetId` or image fill source via asset-aware fill |
| `alt` | string | all supported nodes | `altText` (legacy `ImageNode.alt` fallback) |
| `decorative` | boolean | all supported nodes | `decorative` |
| `interaction.trigger` | enum | all supported nodes | `interaction.trigger`: `click`, `hover` |
| `interaction.action` | enum | all supported nodes | `interaction.action.kind`: `none`, `navigate`, `open-link` |
| `interaction.url` | string | all supported nodes | `interaction.action.link.target` and legacy `link.target` |
| `interaction.page` | integer or enum | all supported nodes | `interaction.action.to` and `pageId` |

Example: a text node named `main.title` exposes `main.title.text`, `main.title.alt`, `main.title.decorative` and the four interaction leaves. The base `main.title` is an object namespace, not a string value. Image nodes expose `image` instead of `text`. No irrelevant content paths are generated. Common properties are available even if unset in the template. Unknown node types are not bindable until supported.

### 3.2 Reserved names and validation

- Base paths are case-sensitive dot-separated identifiers matching `[A-Za-z_][A-Za-z0-9_]*` per segment. No arrays, empty segments or numeric indices in v1.
- Reserve all generated property segments globally in author-defined base names: `text`, `image`, `alt`, `decorative`, `interaction`, `trigger`, `action`, `url`, `page`. Also reserve `__proto__`, `prototype`, `constructor` for safety. The registry derives the reserved property list, so new suffixes require a compatibility review before release. Existing legacy labels are unaffected. `main.title` is valid; `main.title.text` is a generated path and cannot be assigned as a base name.
- Reject scalar/object collisions and overlapping base namespaces (e.g. `main` and `main.title`). Identical base names may target multiple nodes only if their generated property sets, types and applicable constraints are compatible; otherwise reject. A shared path updates all matching nodes. Requiredness aggregates with OR and maximum lengths with minimum; conflicting aspect constraints are invalid.
- One descriptor per node. Validate current document membership, fixed kind and supported type on save; reject stale IDs and duplicate descriptors. `maxChars` positive integer; `aspect` positive number. Constraints `required`, `maxChars`, `aspect` apply to the primary content leaf only, not alt/interaction. Named-only properties have no required primary value. Missing optional properties preserve source values.
- Legacy required but unnamed content fields block named schema/generation with a configuration error. Existing node-ID operations remain available.

### 3.3 Property setter semantics

Text: preserve existing whole-node first-run styling, allow explicit empty strings for optional content, reject missing required content. Image: resolve authorized asset references using existing asset services; use verified dimensions and crop-reset semantics; enforce aspect if supplied; do not fetch arbitrary external URLs.

Accessibility: `alt` writes `altText`; for images normalize/remove the legacy `alt` fallback when setting or clearing the description so stale text cannot reappear. `decorative: true` clears both description slots; reject a request supplying a nonempty `alt` and `decorative: true` together, or a nonempty `alt` on an already decorative node unless the request turns decorative off. Empty alt clears the description. Preserve unrelated properties.

Interaction: apply supplied leaves together as one patch to the existing interaction (never mutate arbitrary JSON paths). API enums follow the actual code, not translated UI labels. `page` accepts a one-based page number in the source document, or `next`, `prev`, `first`, `last`; resolve to the actual page ID before copy and remap on persistence. `url` accepts absolute HTTP(S) or `mailto:` only; reject unsafe schemes and control characters. Set `ElementLink.kind` to `url` or `email` accordingly.

- Missing interaction leaves preserve compatible existing values. A new action defaults to trigger `click` if not specified. An explicit action change to `navigate` needs a page (or use `next` by default); `open-link` needs a valid URL, either supplied or already compatible. URL-only/page-only requests update the existing matching action; if no matching action exists, return 422 and require the action. Trigger-only requires an existing active interaction. Reject simultaneous URL and page, targets inconsistent with the effective action, or trigger/target with `action: none`.
- `none` clears both `interaction` and legacy `link`. `open-link` sets both, matching `editor.ts:setInteraction`; navigation clears legacy `link`. Explicit legacy action changes remove `actionV2` to prevent it shadowing the new action. If an existing `actionV2` is present, trigger-only may preserve it; URL/page updates require an explicit supported action. V2 media/animation action configuration is deferred; unchanged V2 data is preserved.
- Validate the effective merged state before writes/renders. Apply all named updates to a clone; failure never leaves a partially modified document. No generic `setByPath` of document internals.

## 4. Editor UI — Variable input in existing Properties panel

### 4.1 Upstream implementation analysis

`frontend/src/components/editor/PropertiesPanel.tsx` already subscribes to `useEditor` revision and selection and resolves a single node via `selection.length === 1 ? locate(doc, selection[0]) : null` (around line 735). It mounts `InteractionSection` and `NodeAccessibilitySection` for the selected node (around lines 2088–2089). It calculates `locked` from node lock, collaborative lock and brand lock. Reuse these controls and permission state.

- `NodeAccessibilitySection` reads generic `altText` first and legacy image `alt` as fallback; calls `setNodeAltText` and `setNodeDecorative`.
- `InteractionSection` uses `click`/`hover`, `none`/`navigate`/`open-link`, navigation destinations, and an open-link target input. It also exposes newer V2 actions where supported. `setAction` clears stale `actionV2` when switching to a legacy action.
- `frontend/src/store/editor.ts` implements these setters as undoable `perform` operations. `setInteraction` mirrors open-link into legacy `link`; `setNodeDecorative` clears generic `altText`. Backend property setters must reproduce the relevant semantics, with explicit handling of the older image alt fallback.

### 4.2 Minimal UI change

Add a `Variable` section/input to the existing single-node Properties panel. No Assign variables toolbar toggle, purple chips, canvas overlays, or separate mapping dialog. Normal node selection already identifies the target.

```text
Canvas                       Right Properties panel
+----------------------+     +---------------------------+
| +------------------+ |     | Variable                  |
| |  Annual event    | | --> | [ main.title            ] |
| +------------------+ |     | Type: Text (read-only)    |
|                      |     | Generated paths (copy)    |
|                      |     | .text                     |
|                      |     | .alt                      |
|                      |     | .decorative               |
|                      |     | .interaction.trigger      |
|                      |     | .interaction.action       |
|                      |     | .interaction.url          |
|                      |     | .interaction.page         |
|                      |     | Label / constraints       |
|                      |     | Accessibility (existing)  |
|                      |     | Interaction (existing)    |
+----------------------+     +---------------------------+
```

- Mount a small `NodeVariableSection` alongside the existing sections when one supported node is selected. Read the selected descriptor by internal node ID; do not show IDs. Display fixed kind with an optional icon. Disable for locked/read-only nodes; hide on no selection or multi-selection.
- Typing a valid base path then committing (Enter/blur) assigns it; clearing removes the named binding (preserve any pre-existing legacy descriptor). Allow registration of a previously unmarked node, unlike the old chip mode. Use optional label, hint and content constraints in a compact expandable section; named-only nodes have no content constraints.
- Show a read-only list of generated full paths (copyable) or collapsed summary. Existing Accessibility and Interaction controls remain the place to edit actual default values; the Variable input controls the API namespace, not the default property values.
- Load `GET /api/v2/designs/{id}/fillable-fields` in the design editor, or the `/api/v2/templates/{id}/fillable-fields` equivalent when managing a saved template. Use the existing editor store/undo and collaborative document mutation flow for design metadata (add an undoable binding setter following `perform` conventions). Persist via normal snapshot/autosave; direct PUT updates must reconcile into live Yjs state, not race with client autosave. For saved templates, use PUT on the template JSONB document; if editing as a design copy, save the resulting template explicitly instead of silently editing its source.
- Inline validation for reserved names, malformed paths and collisions; retain invalid draft locally without persisting. Commit valid assignment atomically; ensure node deletion/duplication does not leave dangling descriptors. Template copy remaps IDs but preserves names. Built-in templates are read-only until copied.

## 5. REST API

### 5.1 API versioning and field configuration

`/api/v1` remains the released legacy API. Do not extend its request/response DTOs, enums, routes or authentication requirements as part of this feature. `/api/v2` introduces the named-variable contract. Mount only the feature routes listed below under v2; other operations continue using v1 until explicitly versioned. Both versions share the same database, document storage and rendering services. No query parameter is needed to select the response format.

| Method | Route suffix | v1 | v2 |
|---|---|---|---|
| GET | `/designs/{id}/fillable-fields` | Legacy array | Named descriptors + generated properties |
| GET | `/templates/{id}/fillable-fields` | Legacy array | Named descriptors + generated properties; repaired lookup |
| PUT | `/designs/{id}/fillable-fields` | Not added | Save named assignments |
| PUT | `/templates/{id}/fillable-fields` | Not added | Save named assignments |
| GET | `/designs/{id}/schema` | Not added | JSON Schema |
| GET | `/templates/{id}/schema` | Not added | JSON Schema |
| POST | `/designs/{id}/autofill` | `values` (node IDs) | `data` (named paths) |
| POST | `/designs/bulk-create` | `rows` (node IDs) | `dataRows` (named paths) |
| POST | `/templates/{id}/apply` | `workspaceId` only | `workspaceId`, optional named `data` |
| POST | `/templates/{id}/render.{format}` | Not added | Stateless rendering (hyc, pdf, png, svg, jpg) |

**v1 GET example** (unchanged; no `variable` or `properties`, no named-only descriptors):

```json
[
  {
    "nodeId": "node-001",
    "kind": "text",
    "label": "Main title",
    "constraints": { "required": true, "maxChars": 100 }
  }
]
```

**v2 GET example** follows. GET returns an array of named/assignable descriptors; legacy unassigned fields may appear without a `variable` or generated paths so they can be assigned. New named-only descriptors may use `kind: "properties"`. PUT accepts the descriptor array and returns its normalized v2 form (200). PUT is an atomic replacement of named assignments with optimistic concurrency (e.g. If-Match document revision); validate additions against existing nodes and derive fixed kinds. Omitting a named-only descriptor removes its binding; never silently remove legacy registered fields. Clearing `variable` on a legacy descriptor preserves its legacy registration. Generated `properties` are read-only: recompute server-side, not persisted; PUT may omit them and must never trust them as setters. Return 409 on stale revision. Use separate version-specific public DTOs and shared internal services.

```json
[
  {
    "nodeId": "node-001",
    "variable": "main.title",
    "kind": "text",
    "label": "Main title",
    "constraints": { "required": true, "maxChars": 100 },
    "properties": [
      { "path": "main.title.text", "type": "string" },
      { "path": "main.title.alt", "type": "string" },
      { "path": "main.title.decorative", "type": "boolean" },
      { "path": "main.title.interaction.trigger", "type": "string", "enum": ["click", "hover"] },
      { "path": "main.title.interaction.action", "type": "string", "enum": ["none", "navigate", "open-link"] },
      { "path": "main.title.interaction.url", "type": "string" },
      { "path": "main.title.interaction.page", "type": ["integer", "string"] }
    ]
  }
]
```

### 5.2 JSON Schema endpoints

Return Draft 2020-12 directly (`200`, `application/schema+json`). Build from authorized descriptors and registry; no duplicate schema persistence. Example for the preceding text node (one-page source):

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Event card",
  "type": "object",
  "properties": {
    "main": {
      "type": "object",
      "properties": {
        "title": {
          "type": "object",
          "title": "Main title",
          "properties": {
            "text": { "type": "string", "minLength": 1, "maxLength": 100 },
            "alt": { "type": "string" },
            "decorative": { "type": "boolean" },
            "interaction": {
              "type": "object",
              "properties": {
                "trigger": { "enum": ["click", "hover"] },
                "action": { "enum": ["none", "navigate", "open-link"] },
                "url": { "type": "string", "format": "uri", "pattern": "^(https?://|mailto:)" },
                "page": {
                  "oneOf": [
                    { "type": "integer", "minimum": 1, "maximum": 1 },
                    { "enum": ["next", "prev", "first", "last"] }
                  ]
                }
              },
              "additionalProperties": false,
              "not": { "required": ["url", "page"] },
              "allOf": [
                {
                  "if": { "required": ["action"], "properties": { "action": { "const": "none" } } },
                  "then": { "not": { "anyOf": [{ "required": ["trigger"] }, { "required": ["url"] }, { "required": ["page"] }] } }
                },
                {
                  "if": { "required": ["action"], "properties": { "action": { "const": "navigate" } } },
                  "then": { "not": { "required": ["url"] } }
                },
                {
                  "if": { "required": ["action"], "properties": { "action": { "const": "open-link" } } },
                  "then": { "not": { "required": ["page"] } }
                }
              ]
            }
          },
          "required": ["text"],
          "additionalProperties": false,
          "not": { "required": ["decorative", "alt"], "properties": { "decorative": { "const": true }, "alt": { "minLength": 1 } } }
        }
      },
      "required": ["title"]
    }
  },
  "required": ["main"]
}
```

Rules: expand namespaces into nested objects; required primary content propagates required ancestors. Common properties are optional. `label`/`hint` map to title/description. Duplicate compatible bindings merge constraints deterministically. Root/namespace extra fields allowed and ignored; reject unknown properties within bound nodes and interaction objects (catch misspelled suffixes). Missing optional values preserve defaults; explicit null invalid. Schema uses actual page count. Runtime additionally validates effective interaction/accessibility state, URL safety and asset permissions/aspect (state-dependent constraints not fully expressible in portable schema). Return 422 with path-specific errors before writes/renders. Empty schema when no named fields and no required unmapped content.

## 6. Named generation and compatibility

Example persistent generation:

```http
POST /api/v2/templates/{id}/apply
Content-Type: application/json
```

```json
{
  "workspaceId": "target-workspace-id",
  "data": {
    "main": {
      "title": {
        "text": "Annual Conference",
        "alt": "Conference title",
        "decorative": false,
        "interaction": {
          "trigger": "click",
          "action": "open-link",
          "url": "https://example.com/event"
        }
      }
    }
  }
}
```

Return `201 {"designId":"..."}`. Plain Apply without data remains available in both versions. v1 Autofill continues accepting `values`; v2 accepts `data` only. v1 Bulk Create continues accepting `rows`; v2 accepts `dataRows` only, preserving the 200-row cap and per-row failure reporting. Reject legacy-only or mixed payloads on v2 rather than silently ignoring them. Existing v1 title patterns remain unchanged; v2 may reuse the title resolver using primary content values mapped to node IDs/labels. Named-only property bindings do not supply a legacy title value. The v1 behavior for unknown JSON request fields remains as implemented; it is not tightened by this feature.

Stateless `POST /api/v2/templates/{id}/render.pdf` accepts the nested data object directly (without workspaceId/data wrapper), returns binary PDF. Other formats reuse existing renderers; `render.hyc` returns filled JSON. Do not persist intermediate designs/snapshots or mutate source. Interaction metadata is retained in HYC; interactive behavior and accessibility in exported formats depend on actual renderer support. PNG/JPEG cannot carry clickable interactions; PDF/SVG support must be tested rather than promised.

```mermaid
flowchart LR
    A[Authorized document] --> B[Named descriptors]
    R[Property registry] --> B
    B --> C[GET schema]
    B --> D[Validate and resolve]
    E[Nested JSON] --> D
    R --> D
    D --> F[Apply content and property setters to clone]
    F --> G{Operation}
    G -->|Apply or Bulk Create| H[Remap IDs and persist]
    G -->|Autofill| I[Save checkpoint]
    G -->|Render| J[Existing renderer / HYC]
```

## 7. Implementation plan and acceptance criteria

1. Extend shared DTOs and metadata read/write; repair custom template lookup, seed normalization and ID remapping. Add the property registry and pure path/schema/validation/setter functions alongside `backend/internal/bulkcreate/fill.go`; reuse existing text/image fill where appropriate and add presence-aware content updates.
2. Add `NodeVariableSection` to `PropertiesPanel.tsx`, editor store mutation, separate v2 SDK methods and GET/PUT routes. Mount a dedicated `/api/v2` route group with existing middleware; keep `/api/v1` routing and SDK defaults intact. Reconcile metadata with live Yjs and existing locks. Update schema endpoints and OpenAPI.
3. Implement v2 Apply, Autofill, Bulk Create and stateless render as thin handlers over shared services; retain existing v1 handlers and node-ID request/response types. Require editor permission for design writes, owner/authorized workspace editor for template writes; enforce visibility on reads. API-key allowlist currently guards v1 design IDs; add explicit version-aware v2 read/write/export allowlist entries and template-scoped tenancy checks, without broadening v1 access. Existing session and workspace authorization remain mandatory. Authorize assets, rate-limit and cap input/output/render time. Never log payload values.
4. Test: select any supported node, assign base name, save/reload; common property paths generated even when unset, type-specific paths only where supported, forbidden segments and overlaps rejected, shared names consistent. Schema valid and deterministic with typed leaves, required ancestors and conditional action rules. Unknown node property, unsafe URL, invalid page, incompatible action and stale revision fail before any mutation. Test alt clearing including legacy fallback, decorative transition, link mirroring, actionV2 removal, partial patches, page ID remapping, empty text, missing optional values, legacy node-ID compatibility, template copy, collaboration/autosave, and no intermediate records for stateless renders. Verify interactive playback and actual exported hyperlink/accessibility fidelity separately. Add contract regression tests for v1 response shape, legacy kind enum, required-field validation, existing template lookup behavior, node-ID payloads, response status and authorization. Test v1 metadata writes preserve v2 assignments; v2 assignments must not alter v1 field discovery or validation. Verify v2-only routes are not mounted under v1 and legacy SDK consumers require no changes.

## 8. Source references and scope

- [PropertiesPanel.tsx](https://github.com/hyscaler/HyCanvas/blob/development/frontend/src/components/editor/PropertiesPanel.tsx): selected node, lock state, `InteractionSection`, `NodeAccessibilitySection`.
- [Editor store](https://github.com/hyscaler/HyCanvas/blob/development/frontend/src/store/editor.ts): `setNodeAltText`, `setNodeDecorative`, `setInteraction`.
- [Node schema](https://github.com/hyscaler/HyCanvas/blob/development/packages/schema/src/schema.ts): `NodeBase`, `Interaction`, `InteractionAction`, `ElementLink`, `ImageNode`.
- [Bulk merge](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/bulkcreate/bulkcreate.go), [fill](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/bulkcreate/fill.go), [metadata](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/persistence/brandmeta.go), [template repository](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/templates/repository.go), [deep copy](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/templates/transform.go).
- [Template routes](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/httpapi/templates.go), [render routes](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/httpapi/render.go), [API key allowlist](https://github.com/hyscaler/HyCanvas/blob/development/backend/internal/httpapi/apikeyauth.go).

Revision 1.2 replaces the v1.1 overlay UI and changes the proposed input contract from scalar base variables to property namespaces. v1.1 was not implemented, so this is a PRD contract change, not a migration of released API clients. Decisions introduced: globally reserved segments, fixed property allowlist, named-only `properties` kind, one-based page numbers plus navigation aliases, partial interaction patches, decorative flag, URL scheme allowlist. Future properties (color, geometry, chart data, QR value, V2 media actions) require explicit registry entries and validation; do not auto-expose every JSON member. Based on upstream development source, not live deployment; no code has been modified or tested.


Revision 1.3 replaces the previous single-version additive API strategy with explicit v1/v2 separation. The new editor uses v2 for named variables; existing Bulk Create and other legacy clients continue using v1. Storage remains shared, with an internal legacy-registration marker and version-specific projections to prevent new bindings from changing old behavior. The known custom-template lookup defect is corrected in v2 only for this release. No implementation or deployment has been performed.
