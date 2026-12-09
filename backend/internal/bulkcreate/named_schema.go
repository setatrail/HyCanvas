package bulkcreate

import "strings"

type schema = map[string]any

func namedObject(closed bool) schema {
	out := schema{"type": "object", "properties": schema{}}
	if closed {
		out["additionalProperties"] = false
	}
	return out
}

func requireSchemaProperty(object schema, name string) {
	required, _ := object["required"].([]string)
	for _, other := range required {
		if other == name {
			return
		}
	}
	object["required"] = append(required, name)
}

func schemaChild(object schema, name string, closed bool) schema {
	properties := asObj(object["properties"])
	child := asObj(properties[name])
	if child == nil {
		child = namedObject(closed)
		properties[name] = child
	}
	return child
}

func (p *NamedPlan) Schema(title string) (map[string]any, error) {
	if err := p.checkReady(); err != nil {
		return nil, err
	}
	root := namedObject(false)
	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	root["title"] = title
	for _, g := range p.groups {
		f := g.field
		obj := root
		required := f.Constraints != nil && f.Constraints.Required && f.Kind != "properties"
		parts := strings.Split(f.Variable, ".")
		for i, part := range parts {
			if required {
				requireSchemaProperty(obj, part)
			}
			obj = schemaChild(obj, part, i == len(parts)-1)
		}
		obj["title"] = f.Label
		if f.Hint != "" {
			obj["description"] = f.Hint
		}
		obj["not"] = schema{
			"required":   []string{"decorative", "alt"},
			"properties": schema{"decorative": schema{"const": true}, "alt": schema{"type": "string", "minLength": 1}},
		}
		for _, prop := range namedProperties {
			if prop.kind != "" && prop.kind != f.Kind {
				continue
			}
			parent, leaf, nested := strings.Cut(prop.suffix, ".")
			target := obj
			if nested {
				target = schemaChild(obj, parent, true)
			} else {
				leaf = parent
			}
			asObj(target["properties"])[leaf] = p.propertySchema(prop, f.Constraints)
			if required && prop.kind != "" {
				requireSchemaProperty(obj, leaf)
			}
		}
		interaction := schemaChild(obj, "interaction", true)
		interaction["not"] = schema{"required": []string{"url", "page"}}
		interaction["allOf"] = []schema{
			actionRule("none", "trigger", "url", "page"),
			actionRule("navigate", "url"),
			actionRule("open-link", "page"),
		}
	}
	return root, nil
}

func actionRule(action string, forbidden ...string) schema {
	choices := make([]schema, 0, len(forbidden))
	for _, name := range forbidden {
		choices = append(choices, schema{"required": []string{name}})
	}
	return schema{
		"if":   schema{"required": []string{"action"}, "properties": schema{"action": schema{"const": action}}},
		"then": schema{"not": schema{"anyOf": choices}},
	}
}

func (p *NamedPlan) propertySchema(prop namedProperty, c *NamedConstraints) schema {
	out := schema{"type": prop.typ}
	if prop.enum != nil {
		out["enum"] = prop.enum
	}
	switch prop.suffix {
	case "text":
		if c != nil && c.MaxChars != nil {
			out["maxLength"] = *c.MaxChars
		}
	case "image":
		out["minLength"] = 1
	case "interaction.url":
		out["format"] = "uri"
		out["pattern"] = "^([hH][tT][tT][pP][sS]?://|[mM][aA][iI][lL][tT][oO]:)"
	case "interaction.page":
		delete(out, "type")
		out["oneOf"] = []schema{
			{"type": "integer", "minimum": 1, "maximum": len(p.pages)},
			{"type": "string", "enum": pageDestinations},
		}
	}
	if prop.kind != "" && c != nil && c.Required {
		out["minLength"] = 1
	}
	return out
}
