package bulkcreate

import (
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const editableFields = "brandEditableFields"
const maxNamedFields = 500

type NamedConstraints struct {
	Required bool     `json:"required,omitempty"`
	MaxChars *int     `json:"maxChars,omitempty"`
	Aspect   *float64 `json:"aspect,omitempty"`
}

type NamedField struct {
	NodeID      string            `json:"nodeId"`
	Variable    string            `json:"variable,omitempty"`
	Kind        string            `json:"kind,omitempty"`
	Label       string            `json:"label,omitempty"`
	Hint        string            `json:"hint,omitempty"`
	Constraints *NamedConstraints `json:"constraints,omitempty"`
	Properties  []NamedProperty   `json:"properties,omitempty"`
}

type NamedProperty struct {
	Path string   `json:"path"`
	Type any      `json:"type"`
	Enum []string `json:"enum,omitempty"`
}

type NamedError struct{ Path, Message string }

func (e *NamedError) Error() string { return e.Path + ": " + e.Message }

func invalid(path, message string) error { return &NamedError{path, message} }

type NamedImage struct {
	URL, MIME     string
	Width, Height int
}

type ResolveImage func(assetID string) (NamedImage, error)

type namedProperty struct {
	suffix string
	kind   string
	typ    any
	enum   []string
	set    func(namedMutation, any) error
}

var namedProperties = []namedProperty{
	{suffix: "text", kind: "text", typ: "string", set: setNamedText},
	{suffix: "image", kind: "image", typ: "string", set: setNamedImage},
	{suffix: "alt", typ: "string", set: setNamedAlt},
	{suffix: "decorative", typ: "boolean", set: setNamedDecorative},
	{suffix: "interaction.trigger", typ: "string", enum: []string{"click", "hover"}},
	{suffix: "interaction.action", typ: "string", enum: []string{"none", "navigate", "open-link"}},
	{suffix: "interaction.url", typ: "string"},
	{suffix: "interaction.page", typ: []string{"integer", "string"}, enum: nil},
}

var pageDestinations = []string{"next", "prev", "first", "last"}

var baseName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

func reservedSegments() []string {
	out := []string{"__proto__", "prototype", "constructor"}
	for _, p := range namedProperties {
		for _, part := range strings.Split(p.suffix, ".") {
			if !slices.Contains(out, part) {
				out = append(out, part)
			}
		}
	}
	return out
}

func namedKind(node map[string]any) string {
	switch node["type"] {
	case "text", "image":
		return str(node["type"])
	case "shape", "line", "path", "icon", "sticker", "group", "frame", "grid", "video", "audio", "table", "chart",
		"embed", "qr", "connector", "mask", "boolean", "sticky", "ink", "mindmap", "boardview", "diagramcode", "stamp":
		if imageTarget(node) != nil {
			return "image"
		}
		return "properties"
	}
	return ""
}

// NamedCapabilities supplies the editor with the same suffixes and reserved names as the server.
func NamedCapabilities() map[string]any {
	kinds := map[string][]NamedProperty{}
	for _, kind := range []string{"text", "image", "properties"} {
		kinds[kind] = propertiesFor(kind, "")
	}
	return map[string]any{"kinds": kinds, "reserved": reservedSegments()}
}

func propertiesFor(kind, base string) []NamedProperty {
	var out []NamedProperty
	for _, p := range namedProperties {
		if p.kind == "" || p.kind == kind {
			path := p.suffix
			if base != "" {
				path = base + "." + path
			}
			out = append(out, NamedProperty{path, p.typ, p.enum})
		}
	}
	return out
}

func str(v any) string { s, _ := v.(string); return s }

func parseNamedField(row map[string]any, kind string) (NamedField, error) {
	out := NamedField{NodeID: str(row["nodeId"]), Variable: str(row["variable"]), Kind: kind}
	options := row
	if named := asObj(row["named"]); named != nil {
		options = named
	}
	out.Label, out.Hint = str(options["label"]), str(options["hint"])
	if out.Label == "" {
		out.Label = out.Variable
	}
	if raw := asObj(options["constraints"]); raw != nil && kind != "properties" {
		c := &NamedConstraints{}
		c.Required, _ = raw["required"].(bool)
		if kind == "text" && raw["maxChars"] != nil {
			n, ok := raw["maxChars"].(float64)
			valid := ok && n > 0 && n < float64(math.MaxInt) && math.Trunc(n) == n
			if valid {
				v := int(n)
				c.MaxChars = &v
			} else if out.Variable != "" {
				return out, invalid(out.Variable+".text", "maxChars must be a positive integer")
			}
		}
		if kind == "image" && raw["aspect"] != nil {
			v, ok := raw["aspect"].(float64)
			if ok && v > 0 {
				c.Aspect = &v
			} else if out.Variable != "" {
				return out, invalid(out.Variable+".image", "aspect must be positive")
			}
		}

		out.Constraints = c
	}
	return out, nil
}

type namedGroup struct {
	field NamedField
	nodes []string
}

type NamedPlan struct {
	Fields           []NamedField
	groups           []*namedGroup
	pages            []any
	unmappedRequired bool
}

// ValidateNamedMetadata applies the named contract to full-file writes from the editor.
func ValidateNamedMetadata(file map[string]any) error {
	for _, entry := range asArr(asObj(file["meta"])[editableFields]) {
		raw := asObj(entry)
		if _, present := raw["variable"]; present {
			_, err := PlanNamed(file)
			return err
		}
	}
	return nil
}

// PlanNamed reads assignments without changing the source or projecting them onto v1.
func PlanNamed(file map[string]any) (*NamedPlan, error) {
	plan := &NamedPlan{Fields: []NamedField{}, pages: asArr(file["pages"])}
	groups, seen := map[string]*namedGroup{}, map[string]bool{}
	namedCount := 0
	for _, entry := range asArr(asObj(file["meta"])[editableFields]) {
		raw := asObj(entry)
		if value, present := raw["variable"]; present {
			if _, ok := value.(string); !ok {
				return nil, invalid("fields", "variable must be a string")
			}
		}
		id, base := str(raw["nodeId"]), str(raw["variable"])
		if base != "" {
			namedCount++
			if namedCount > maxNamedFields {
				return nil, invalid("fields", "too many descriptors")
			}
		}
		if id == "" {
			if base != "" {
				return nil, invalid(base, "assigned node is missing")
			}
			continue
		}
		if named, found := seen[id]; found && (named || base != "") {
			return nil, invalid("fields", "a named node may have only one descriptor")
		}
		seen[id] = base != ""
		legacy := raw["legacy"] != false
		kind := namedKind(findNode(file, id))
		if (base == "" || kind == "properties") && legacy && asObj(raw["constraints"])["required"] == true {
			plan.unmappedRequired = true
		}
		if kind == "" {
			if base != "" {
				return nil, invalid(base, "assigned node is missing or unsupported")
			}
			continue
		}
		field, err := parseNamedField(raw, kind)
		if err != nil {
			return nil, err
		}
		if base != "" {
			if err := validateBase(base); err != nil {
				return nil, err
			}
			field.Properties = propertiesFor(kind, base)
			if g := groups[base]; g != nil {
				if g.field.Kind != kind {
					return nil, invalid(base, "shared names must have compatible property types")
				}
				if err := mergeConstraints(&g.field, field); err != nil {
					return nil, err
				}
				g.nodes = append(g.nodes, id)
			} else {
				for _, g := range plan.groups {
					other := g.field.Variable
					if strings.HasPrefix(base, other+".") || strings.HasPrefix(other, base+".") {
						return nil, invalid(base, "variable namespaces cannot overlap")
					}
				}
				g := &namedGroup{field, []string{id}}
				groups[base] = g
				plan.groups = append(plan.groups, g)
			}
		}
		plan.Fields = append(plan.Fields, field)
	}
	return plan, nil
}

func validateBase(base string) error {
	if len(base) > 160 || !baseName.MatchString(base) {
		return invalid(base, "use dot-separated identifiers of at most 160 characters")
	}
	for _, part := range strings.Split(base, ".") {
		if slices.Contains(reservedSegments(), part) {
			return invalid(base, "variable contains a reserved segment")
		}
	}
	return nil
}

func mergeConstraints(first *NamedField, later NamedField) error {
	if later.Constraints == nil {
		return nil
	}
	merged := NamedConstraints{}
	if first.Constraints != nil {
		merged = *first.Constraints
	}
	c := later.Constraints
	merged.Required = merged.Required || c.Required
	if c.MaxChars != nil && (merged.MaxChars == nil || *c.MaxChars < *merged.MaxChars) {
		merged.MaxChars = c.MaxChars
	}
	if merged.Aspect == nil {
		merged.Aspect = c.Aspect
	} else if c.Aspect != nil && *merged.Aspect != *c.Aspect {
		return invalid(first.Variable+".image", "shared names cannot have different aspect constraints")
	}
	first.Constraints = &merged
	return nil
}

// ReplaceNamed validates an atomic replacement while preserving existing legacy registrations.
func ReplaceNamed(file map[string]any, fields []NamedField) (map[string]any, *NamedPlan, error) {
	if len(fields) > maxNamedFields {
		return nil, nil, invalid("fields", "too many descriptors")
	}
	next := cloneFile(file)
	meta := asObj(next["meta"])
	if meta == nil {
		meta = map[string]any{}
		next["meta"] = meta
	}
	rows := []any{}
	legacy, seen := map[string]map[string]any{}, map[string]bool{}
	for _, entry := range asArr(meta[editableFields]) {
		row := asObj(entry)
		if row == nil || row["legacy"] == false {
			continue
		}
		delete(row, "variable")
		delete(row, "named")
		legacy[str(row["nodeId"])] = row
		rows = append(rows, row)
	}
	for _, f := range fields {
		node := findNode(next, f.NodeID)
		kind := namedKind(node)
		if f.NodeID == "" || seen[f.NodeID] || kind == "" || (f.Kind != "" && f.Kind != kind) {
			return nil, nil, invalid("fields", "duplicate or unsupported node, or incorrect binding kind")
		}
		seen[f.NodeID] = true
		if f.Variable == "" {
			continue
		}
		if err := validateBase(f.Variable); err != nil {
			return nil, nil, err
		}
		row := legacy[f.NodeID]
		if row == nil {
			row = map[string]any{"nodeId": f.NodeID, "legacy": false, "kind": kind, "label": f.Variable}
			rows = append(rows, row)
		}
		options := map[string]any{"label": f.Label, "hint": f.Hint}
		if c := f.Constraints; c != nil {
			raw := map[string]any{"required": c.Required}
			if kind == "properties" && (c.Required || c.MaxChars != nil || c.Aspect != nil) ||
				kind != "text" && c.MaxChars != nil || kind != "image" && c.Aspect != nil {
				return nil, nil, invalid(f.Variable, "constraint does not apply to this binding")
			}
			if c.MaxChars != nil {
				raw["maxChars"] = float64(*c.MaxChars)
			}
			if c.Aspect != nil {
				raw["aspect"] = *c.Aspect
			}
			options["constraints"] = raw
		}
		row["variable"], row["named"] = f.Variable, options
	}
	meta[editableFields] = rows
	p, err := PlanNamed(next)
	return next, p, err
}

func (p *NamedPlan) checkReady() error {
	if p.unmappedRequired {
		return invalid("fields", "a required legacy field has no variable")
	}
	return nil
}

func (p *NamedPlan) Apply(file map[string]any, data map[string]any, resolve ResolveImage) (map[string]any, map[string]string, error) {
	if err := p.checkReady(); err != nil {
		return nil, nil, err
	}
	next := cloneFile(file)
	titles := map[string]string{}
	for _, g := range p.groups {
		f := g.field
		input := data
		path := ""
		for _, part := range strings.Split(f.Variable, ".") {
			path = strings.TrimPrefix(path+"."+part, ".")
			v, exists := input[part]
			if !exists {
				input = nil
				break
			}
			input = asObj(v)
			if input == nil {
				return nil, nil, invalid(path, "expected an object")
			}
		}
		if err := p.validateInput(f, input); err != nil {
			return nil, nil, err
		}
		for _, id := range g.nodes {
			node := findNode(next, id)
			if err := p.applyNode(next, node, f, input, resolve); err != nil {
				return nil, nil, err
			}
			if v, ok := input[f.Kind].(string); ok {
				titles[id] = v
			}
		}
	}
	return next, titles, nil
}

func (p *NamedPlan) validateInput(f NamedField, input map[string]any) error {
	allowed := map[string]bool{}
	for _, prop := range namedProperties {
		if prop.kind != "" && prop.kind != f.Kind {
			continue
		}
		parent, leaf, nested := strings.Cut(prop.suffix, ".")
		allowed[parent] = true
		obj := input
		if nested {
			v, present := input[parent]
			if !present {
				continue
			}
			obj = asObj(v)
			if obj == nil {
				return invalid(f.Variable+"."+parent, "expected an object")
			}
		} else {
			leaf = parent
		}
		v, exists := obj[leaf]
		path := f.Variable + "." + prop.suffix
		if !exists {
			if prop.kind != "" && f.Constraints != nil && f.Constraints.Required {
				return invalid(path, "value is required")
			}
			continue
		}
		if err := p.validateValue(prop, f.Constraints, path, v); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(input)) {
		if !allowed[name] {
			return invalid(f.Variable, "unknown binding property")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(asObj(input["interaction"]))) {
		if !slices.ContainsFunc(namedProperties, func(prop namedProperty) bool { return prop.suffix == "interaction."+name }) {
			return invalid(f.Variable+".interaction", "unknown interaction property")
		}
	}
	return nil
}

func (p *NamedPlan) validateValue(prop namedProperty, c *NamedConstraints, path string, v any) error {
	switch prop.suffix {
	case "decorative":
		if _, ok := v.(bool); !ok {
			return invalid(path, "expected a boolean")
		}
	case "interaction.page":
		switch t := v.(type) {
		case float64:
			if t >= 1 && t <= float64(len(p.pages)) && math.Trunc(t) == t {
				return nil
			}
		case string:
			if slices.Contains(pageDestinations, t) {
				return nil
			}
		}
		return invalid(path, "expected a page number or navigation destination")
	default:
		s, ok := v.(string)
		if !ok {
			return invalid(path, "expected a string")
		}
		if prop.enum != nil && !slices.Contains(prop.enum, s) {
			return invalid(path, "unsupported value")
		}
		if prop.suffix == "interaction.url" && safeLink(s) == nil {
			return invalid(path, "expected an absolute HTTP(S) or mailto URL")
		}
		if prop.kind == "image" && s == "" || prop.kind != "" && c != nil && c.Required && s == "" {
			return invalid(path, "value must not be empty")
		}
		if prop.kind == "text" && c != nil && c.MaxChars != nil && utf8.RuneCountInString(s) > *c.MaxChars {
			return invalid(path, "exceeds maxChars")
		}
	}
	return nil
}

type namedMutation struct {
	file    map[string]any
	node    map[string]any
	input   map[string]any
	field   NamedField
	resolve ResolveImage
}

func (p *NamedPlan) applyNode(file, node map[string]any, field NamedField, input map[string]any, resolve ResolveImage) error {
	m := namedMutation{file, node, input, field, resolve}
	for _, prop := range namedProperties {
		if value, ok := input[prop.suffix]; ok && prop.set != nil {
			if err := prop.set(m, value); err != nil {
				return err
			}
		}
	}
	// The registry validates each interaction leaf, then the combined patch is
	// applied once against the effective interaction.
	if patch := asObj(input["interaction"]); len(patch) > 0 {
		return p.applyInteraction(node, field.Variable+".interaction", patch)
	}
	return nil
}

func setNamedText(m namedMutation, value any) error {
	if text := value.(string); !fillTextNode(m.node, text) && text != "" {
		return invalid(m.field.Variable+".text", "node has no styled text run")
	}
	return nil
}

func setNamedImage(m namedMutation, value any) error {
	path := m.field.Variable + ".image"
	if m.resolve == nil {
		return invalid(path, "image assets are unavailable")
	}
	id := value.(string)
	img, err := m.resolve(id)
	if err != nil || img.Width <= 0 || img.Height <= 0 || img.URL == "" || img.MIME == "" {
		return invalid(path, "image asset is not available in this workspace")
	}
	if c := m.field.Constraints; c != nil && c.Aspect != nil && math.Abs(float64(img.Width)/float64(img.Height)-*c.Aspect) > 0.02 {
		return invalid(path, "image does not match the aspect constraint")
	}
	setImageSource(imageTarget(m.node), id, img.Width, img.Height)
	asset := map[string]any{"id": id, "kind": "image", "url": img.URL, "mime": img.MIME,
		"width": float64(img.Width), "height": float64(img.Height)}
	assets := asArr(m.file["assets"])
	if index := slices.IndexFunc(assets, func(entry any) bool { return asObj(entry)["id"] == id }); index >= 0 {
		assets[index] = asset
	} else {
		assets = append(assets, asset)
	}
	m.file["assets"] = assets
	return nil
}

func clearNamedAlt(node map[string]any) {
	delete(node, "altText")
	if node["type"] == "image" {
		delete(node, "alt")
	}
}

func setNamedAlt(m namedMutation, value any) error {
	alt := value.(string)
	decorative, present := m.input["decorative"].(bool)
	if !present {
		decorative, _ = m.node["decorative"].(bool)
	}
	if decorative && alt != "" {
		return invalid(m.field.Variable+".alt", "decorative nodes cannot have a description")
	}
	clearNamedAlt(m.node)
	if alt != "" {
		m.node["altText"] = alt
	}
	return nil
}

func setNamedDecorative(m namedMutation, value any) error {
	m.node["decorative"] = value
	if value.(bool) {
		clearNamedAlt(m.node)
	}
	return nil
}

func safeLink(s string) map[string]any {
	decoded, decodeErr := url.PathUnescape(s)
	if decodeErr != nil || strings.ContainsFunc(decoded, unicode.IsControl) ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\\' }) {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil
	}
	kind := "url"
	switch u.Scheme {
	case "http", "https":
		if u.Hostname() == "" {
			return nil
		}
	case "mailto":
		if u.Opaque == "" {
			return nil
		}
		kind = "email"
	default:
		return nil
	}
	return map[string]any{"kind": kind, "target": s}
}

func (p *NamedPlan) applyInteraction(node map[string]any, path string, patch map[string]any) error {
	current := asObj(node["interaction"])
	action := asObj(current["action"])
	legacy := asObj(node["link"])
	if current == nil && legacy != nil {
		action = map[string]any{"kind": "open-link", "link": legacy}
	}
	kind := str(action["kind"])
	explicit, changesAction := patch["action"].(string)
	trigger, hasTrigger := patch["trigger"].(string)
	link, hasURL := patch["url"].(string)
	page, hasPage := patch["page"]
	if changesAction {
		kind = explicit
	}
	if hasURL && hasPage || hasURL && kind != "open-link" || hasPage && kind != "navigate" {
		return invalid(path, "target is incompatible with the effective action")
	}
	if !changesAction && current["actionV2"] != nil && (hasURL || hasPage) {
		return invalid(path+".action", "explicit action is required to change this target")
	}
	if kind == "none" && changesAction {
		if hasTrigger {
			return invalid(path+".trigger", "none cannot have a trigger")
		}
		delete(node, "interaction")
		delete(node, "link")
		return nil
	}
	if !changesAction && !hasURL && !hasPage {
		if (kind == "" || kind == "none") && current["actionV2"] == nil {
			return invalid(path+".trigger", "an active interaction is required")
		}
		if current != nil {
			current["trigger"] = trigger
			return nil
		}
	}
	if !hasTrigger {
		trigger = str(current["trigger"])
		if trigger == "" {
			trigger = "click"
		}
	}
	switch kind {
	case "open-link":
		target := safeLink(str(asObj(action["link"])["target"]))
		if hasURL {
			target = safeLink(link)
		}
		if target == nil {
			return invalid(path+".url", "open-link requires a valid URL")
		}
		action = map[string]any{"kind": kind, "link": target}
		node["link"] = maps.Clone(target)
	case "navigate":
		to, pageID := str(action["to"]), str(action["pageId"])
		switch value := page.(type) {
		case float64:
			to, pageID = "page", str(asObj(p.pages[int(value)-1])["id"])
		case string:
			to, pageID = value, ""
		}
		if to == "" {
			to = "next"
		}
		action = map[string]any{"kind": kind, "to": to}
		if to == "page" {
			if pageID == "" || !slices.ContainsFunc(p.pages, func(v any) bool { return asObj(v)["id"] == pageID }) {
				return invalid(path+".page", "page does not exist")
			}
			action["pageId"] = pageID
		}
		delete(node, "link")
	default:
		return invalid(path+".action", "a supported action is required")
	}
	if current == nil {
		current = map[string]any{}
	}
	if changesAction {
		delete(current, "actionV2")
	}
	current["trigger"], current["action"] = trigger, action
	node["interaction"] = current
	return nil
}

func (p *NamedPlan) RenderTitle(pattern string, values map[string]string, title string, index int) string {
	fields := make([]Field, 0, len(p.Fields))
	for _, f := range p.Fields {
		if f.Variable != "" && f.Kind != "properties" {
			fields = append(fields, Field{NodeID: f.NodeID, Label: f.Label})
		}
	}
	return renderTitle(pattern, fields, values, title, index)
}
