package bulkcreate

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func namedFixture(t *testing.T) map[string]any {
	t.Helper()
	var file map[string]any
	err := json.Unmarshal([]byte(`{
	  "pages": [
	    {"id":"p1","children":[
	      {"id":"title","type":"text","content":[{"runs":[{"text":"Original","style":{"fontSize":24}},{"text":"rest"}]}]},
	      {"id":"second","type":"text","content":[{"runs":[{"text":"Copy"}]}]},
	      {"id":"photo","type":"image","alt":"Legacy caption","crop":{"width":4},"source":{"assetId":"old"}}
	    ]},
	    {"id":"p2","children":[]}
	  ],
	  "meta":{"brandEditableFields":[{"nodeId":"title","kind":"text","label":"Legacy","constraints":{"required":true}}]}
	}`), &file)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestNamedPlanSchemaAndMerge(t *testing.T) {
	file := namedFixture(t)
	maxA, maxB := 8, 4
	aspect := 2.0
	fields := []NamedField{
		{NodeID: "title", Variable: "main.title", Label: "Title", Constraints: &NamedConstraints{Required: true, MaxChars: &maxA}},
		{NodeID: "second", Variable: "main.title", Constraints: &NamedConstraints{MaxChars: &maxB}},
		{NodeID: "photo", Variable: "main.photo", Constraints: &NamedConstraints{Aspect: &aspect}},
	}
	named, plan, err := ReplaceNamed(file, fields)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Fields[0].Properties) != 7 || plan.Fields[0].Properties[0].Path != "main.title.text" ||
		plan.Fields[2].Properties[0].Path != "main.photo.image" {
		t.Fatalf("unexpected generated paths: %#v", plan.Fields)
	}
	schema, err := plan.Schema("Test")
	if err != nil {
		t.Fatal(err)
	}
	main := asObj(asObj(schema["properties"])["main"])
	title := asObj(asObj(main["properties"])["title"])
	text := asObj(asObj(title["properties"])["text"])
	if !reflect.DeepEqual(schema["required"], []string{"main"}) ||
		!reflect.DeepEqual(main["required"], []string{"title"}) || text["maxLength"] != 4 || text["minLength"] != 1 {
		t.Fatalf("unexpected schema: %#v", schema)
	}
	conditions := asObj(asObj(title["not"])["properties"])
	interaction := asObj(asObj(title["properties"])["interaction"])
	page := asObj(asObj(interaction["properties"])["page"])
	if asObj(conditions["alt"])["type"] != "string" || page["type"] != nil || len(page["oneOf"].([]map[string]any)) != 2 {
		t.Fatalf("unexpected accessibility or page schema: %#v %#v", conditions, page)
	}
	data := map[string]any{"main": map[string]any{
		"unused": true,
		"title":  map[string]any{"text": "Hi", "interaction": map[string]any{"action": "navigate", "page": float64(2)}},
		"photo":  map[string]any{"image": "asset", "alt": "", "decorative": true},
	}}
	got, titleValues, err := plan.Apply(named, data, func(id string) (NamedImage, error) {
		if id != "asset" {
			t.Fatalf("unexpected asset ID: %q", id)
		}
		return NamedImage{URL: "/api/v1/assets/asset/content", MIME: "image/png", Width: 240, Height: 120}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"title", "second"} {
		node := findNode(got, id)
		run := asObj(asArr(asObj(asArr(node["content"])[0])["runs"])[0])
		nav := asObj(asObj(node["interaction"])["action"])
		if run["text"] != "Hi" || nav["pageId"] != "p2" || titleValues[id] != "Hi" {
			t.Fatalf("node %s was not merged: %#v", id, node)
		}
	}
	photo := findNode(got, "photo")
	if photo["alt"] != nil || photo["altText"] != nil || photo["crop"] != nil || asObj(photo["source"])["naturalWidth"] != float64(240) {
		t.Fatalf("unexpected photo: %#v", photo)
	}
	if asset := asObj(asArr(got["assets"])[0]); asset["id"] != "asset" || asset["mime"] != "image/png" {
		t.Fatalf("generated image is missing its asset reference: %#v", asset)
	}
	if source := findNode(named, "photo"); source["alt"] != "Legacy caption" || source["crop"] == nil {
		t.Fatalf("source was changed: %#v", source)
	}
}

func TestNamedInputRejectsInvalidOrConflictingValues(t *testing.T) {
	file := namedFixture(t)
	named, plan, err := ReplaceNamed(file, []NamedField{{NodeID: "title", Variable: "main.title"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		data string
		path string
	}{
		{`{"main":null}`, "main"},
		{`{"main":{"title":{"text":null}}}`, "main.title.text"},
		{`{"main":{"title":{"typo":"x"}}}`, "main.title"},
		{`{"main":{"title":{"alt":"caption","decorative":true}}}`, "main.title.alt"},
		{`{"main":{"title":{"interaction":{"trigger":"hover"}}}}`, "main.title.interaction.trigger"},
		{`{"main":{"title":{"interaction":{"action":"open-link","url":"javascript:alert(1)"}}}}`, "main.title.interaction.url"},
		{`{"main":{"title":{"interaction":{"action":"navigate","page":3}}}}`, "main.title.interaction.page"},
		{`{"main":{"title":{"interaction":{"action":"none","page":"last"}}}}`, "main.title.interaction"},
	} {
		var data map[string]any
		_ = json.Unmarshal([]byte(test.data), &data)
		if out, _, err := plan.Apply(named, data, nil); err == nil || !strings.HasPrefix(err.Error(), test.path+":") || out != nil {
			t.Errorf("%s: got %#v %v", test.data, out, err)
		}
	}
	data := map[string]any{"main": map[string]any{"title": map[string]any{"text": "", "interaction": map[string]any{"action": "open-link", "url": "https://example.com"}}}}
	findNode(named, "title")["interaction"] = map[string]any{"trigger": "hover", "action": map[string]any{"kind": "none"}, "actionV2": map[string]any{"kind": "play-media"}}
	out, _, err := plan.Apply(named, data, nil)
	if err != nil {
		t.Fatal(err)
	}
	node := findNode(out, "title")
	interaction := asObj(node["interaction"])
	run := asObj(asArr(asObj(asArr(node["content"])[0])["runs"])[0])
	if interaction["actionV2"] != nil || interaction["trigger"] != "hover" ||
		!reflect.DeepEqual(node["link"], asObj(interaction["action"])["link"]) ||
		run["text"] != "" || asObj(run["style"])["fontSize"] != float64(24) {
		t.Fatalf("empty text or link did not preserve the expected state: %#v", node)
	}
}

func TestNamedAssignmentCompatibility(t *testing.T) {
	file := namedFixture(t)
	for _, values := range [][]NamedField{
		{{NodeID: "title", Variable: "title.interaction"}},
		{{NodeID: "title", Variable: "constructor.title"}},
		{{NodeID: "title", Variable: "title"}, {NodeID: "second", Variable: "title.sub"}},
		{{NodeID: "title", Variable: "title"}, {NodeID: "photo", Variable: "title"}},
		{{NodeID: "title", Variable: "title"}, {NodeID: "title", Variable: "title"}},
		{{NodeID: "missing", Variable: "title"}},
		{{NodeID: "title", Variable: "title", Kind: "image"}},
	} {
		if _, _, err := ReplaceNamed(file, values); err == nil {
			t.Fatalf("accepted invalid assignments: %#v", values)
		}
	}
	legacy, _, err := ReplaceNamed(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanNamed(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Schema("Legacy"); err == nil {
		t.Fatal("unnamed required field should block named generation")
	}
}
