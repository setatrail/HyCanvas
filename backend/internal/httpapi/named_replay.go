package httpapi

import (
	"reflect"
	"slices"

	"hycanvas/backend/internal/bulkcreate"
)

type namedReplayOp struct {
	Op       string            `json:"op"`
	Bindings []namedReplayDiff `json:"bindings,omitempty"`
	Nodes    []namedReplayDiff `json:"nodes,omitempty"`
	Assets   []namedReplayDiff `json:"assets,omitempty"`
}

type namedReplayDiff struct {
	ID     string         `json:"id"`
	Before map[string]any `json:"before,omitempty"`
	After  map[string]any `json:"after,omitempty"`
}

func namedReplayPatch(before, after map[string]any) (namedReplayOp, error) {
	out := namedReplayOp{Op: "applyNamedTemplate"}
	oldBindings := bindingRows(before)
	newBindings := bindingRows(after)
	ids := make([]string, 0, len(oldBindings)+len(newBindings))
	for id := range oldBindings {
		ids = append(ids, id)
	}
	for id := range newBindings {
		if oldBindings[id] == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	oldNodes, newNodes := replayNodes(before), replayNodes(after)
	for _, id := range ids {
		a, b := oldBindings[id], newBindings[id]
		old, next := oldNodes[id], newNodes[id]
		if !reflect.DeepEqual(a, b) {
			if old["locked"] == true {
				return out, &bulkcreate.NamedError{Path: "fields", Message: "a selected node is locked"}
			}
			out.Bindings = append(out.Bindings, namedReplayDiff{id, a, b})
		}
		if old == nil || next == nil || b == nil || b["variable"] == nil {
			continue
		}
		diff := namedReplayDiff{id, map[string]any{}, map[string]any{}}
		for _, key := range []string{"content", "source", "fills", "crop", "alt", "altText", "decorative", "link", "interaction"} {
			if !reflect.DeepEqual(old[key], next[key]) {
				diff.Before[key] = old[key]
				diff.After[key] = next[key]
			}
		}
		if len(diff.After) > 0 {
			if old["locked"] == true {
				return out, &bulkcreate.NamedError{Path: "data", Message: "a selected node is locked"}
			}
			out.Nodes = append(out.Nodes, diff)
		}
	}
	oldAssets, newAssets := replayAssetMap(before), replayAssetMap(after)
	keys := make([]string, 0, len(newAssets))
	for id := range newAssets {
		keys = append(keys, id)
	}
	slices.Sort(keys)
	for _, id := range keys {
		if !reflect.DeepEqual(oldAssets[id], newAssets[id]) {
			out.Assets = append(out.Assets, namedReplayDiff{id, oldAssets[id], newAssets[id]})
		}
	}
	return out, nil
}

func replayAssetMap(file map[string]any) map[string]map[string]any {
	raw, _ := file["assets"].([]any)
	out := map[string]map[string]any{}
	for _, entry := range raw {
		row, _ := entry.(map[string]any)
		if id, ok := row["id"].(string); ok {
			out[id] = row
		}
	}
	return out
}

func bindingRows(file map[string]any) map[string]map[string]any {
	meta, _ := file["meta"].(map[string]any)
	raw, _ := meta["brandEditableFields"].([]any)
	out := map[string]map[string]any{}
	for _, entry := range raw {
		row, _ := entry.(map[string]any)
		if id, ok := row["nodeId"].(string); ok {
			out[id] = row
		}
	}
	return out
}

func replayNodes(file map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	var visit func(any)
	visit = func(value any) {
		node, _ := value.(map[string]any)
		if id, ok := node["id"].(string); ok {
			out[id] = node
		}
		for _, key := range []string{"children", "operands"} {
			children, _ := node[key].([]any)
			for _, child := range children {
				visit(child)
			}
		}
		if child := node["child"]; child != nil {
			visit(child)
		}
	}
	pages, _ := file["pages"].([]any)
	for _, page := range pages {
		visit(page)
	}
	return out
}

func markNamedEdit(file map[string]any, id string) {
	meta, _ := file["meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		file["meta"] = meta
	}
	ids, _ := meta["agentEditIds"].([]any)
	if len(ids) >= 100 {
		ids = ids[len(ids)-99:]
	}
	meta["agentEditIds"] = append(slices.Clone(ids), id)
}
