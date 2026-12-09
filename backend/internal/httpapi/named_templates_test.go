package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hycanvas/backend/internal/accounts"
	"hycanvas/backend/internal/apikeys"
	"hycanvas/backend/internal/brand"
	"hycanvas/backend/internal/bulkcreate"
	"hycanvas/backend/internal/persistence"
	"hycanvas/backend/internal/realtime"
	"hycanvas/backend/internal/storage"
	"hycanvas/backend/internal/templates"
	"hycanvas/backend/internal/uploads"
)

func TestNamedTemplateAPIVersions_DB(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, stripSchemaParam(dsn))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	acct := accounts.NewService(tx, "test-jwt-secret")
	user, ws, tokens, err := acct.Signup(ctx, uuid.NewString()+"@example.com", "a-strong-password", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := acct.CreateWorkspace(ctx, user.ID, "Other", "team")
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := persistence.NewService(tx).WithStorage(store).WithSnapshotValidator(bulkcreate.ValidateNamedMetadata)
	tm := templates.NewService(tx, acct, nil)
	upload := uploads.NewService(tx, store, acct)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	pixels := base64.StdEncoding.EncodeToString(picture.Bytes())
	localAsset, err := upload.Upload(ctx, user.ID, ws.ID, "local.png", pixels, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	foreignAsset, err := upload.Upload(ctx, user.ID, other.ID, "foreign.png", pixels, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	keys := apikeys.NewService(tx)
	read, _, err := keys.Mint(ctx, ws.ID, user.ID, "read", []string{"read"})
	if err != nil {
		t.Fatal(err)
	}
	export, _, err := keys.Mint(ctx, ws.ID, user.ID, "export", []string{"export"})
	if err != nil {
		t.Fatal(err)
	}

	previousAuth, previousWS := apiKeyAuth, apiKeyDesignWS
	t.Cleanup(func() { apiKeyAuth, apiKeyDesignWS = previousAuth, previousWS })
	const archive = "https://example.com/HyCanvas/archive/abc123.tar.gz"
	r := NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), Persistence: p, Accounts: acct, APIKeys: keys, Templates: tm,
		Brand: brand.NewService(tx), Uploads: upload, BulkCreate: bulkcreate.NewService(p, acct, tm), Realtime: realtime.NewHub(nil), SourceURL: archive})
	do := func(method, path, token, body, rev string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-Match", rev)
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, req)
		if rr.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, rr.Code, status, rr.Body)
		}
		return rr
	}
	var seed map[string]any
	_ = json.Unmarshal([]byte(agentEditSeed), &seed)
	// Keep the default navigation on the source to verify that copying remaps even untouched links.
	page := asMap(asSlice(seed["pages"])[0])
	node := asMap(asSlice(page["children"])[0])
	node["interaction"] = map[string]any{"trigger": "click", "action": map[string]any{"kind": "navigate", "to": "page", "pageId": "p1"}}
	page["children"] = append(asSlice(page["children"]), map[string]any{
		"id": "photo", "type": "image", "alt": "Old image",
		"size": map[string]any{"width": 10, "height": 10}, "transform": map[string]any{"scaleX": 1, "scaleY": 1},
		"opacity": 1, "blendMode": "normal", "source": map[string]any{"assetId": "placeholder", "naturalWidth": 2, "naturalHeight": 1},
	})
	row, err := p.Create(ctx, ws.ID, "Named", seed, &user.ID)
	if err != nil {
		t.Fatal(err)
	}

	d := "/designs/" + row.ID
	v1, v2 := "/api/v1", "/api/v2"
	session := tokens.Access
	field := `[{"nodeId":"r1","variable":"main.box","kind":"properties","label":"Box"},{"nodeId":"photo","variable":"main.photo","kind":"image","constraints":{"aspect":2}}]`
	initial := do("GET", v2+d+"/fillable-fields", session, "", "", 200)
	tag := initial.Header().Get("ETag")
	assigned := do("PUT", v2+d+"/fillable-fields", session, field, tag, 200)
	if !strings.Contains(assigned.Body.String(), "main.box.interaction.url") || assigned.Header().Get("ETag") == tag ||
		!strings.Contains(assigned.Header().Get("Link"), archive) {
		t.Fatalf("missing fields, revision, or source offer: %v %s", assigned.Header(), assigned.Body)
	}
	do("PUT", v2+d+"/fillable-fields", session, "[]", tag, 409)
	stale, err := p.ListPendingAgentEdits(ctx, row.ID)
	if err != nil || len(stale) != 1 || !strings.Contains(string(stale[0].Ops), "main.box") {
		t.Fatalf("missing live replay: %#v %v", stale, err)
	}
	snapshotBody := func(file map[string]any) string {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"kind": "auto", "file": file})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	snapshotRoute := v1 + d + "/snapshots"
	do("POST", snapshotRoute, session, snapshotBody(seed), "", 409)
	if got := do("GET", v2+d+"/fillable-fields", session, "", "", 200); got.Header().Get("ETag") != assigned.Header().Get("ETag") {
		t.Fatal("the stale autosave rotated the document head")
	}
	current, err := p.LoadFile(ctx, row.ID, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	refs := bindingRows(current.File)
	refs["photo"]["variable"] = "main.box.child"
	do("POST", snapshotRoute, session, snapshotBody(current.File), "", 422)
	if got := do("GET", v2+d+"/fillable-fields", session, "", "", 200); got.Header().Get("ETag") != assigned.Header().Get("ETag") {
		t.Fatal("saving incompatible bindings rotated the document head")
	}
	refs["photo"]["variable"] = "main.photo"
	current.File["title"] = "Unrelated local edit"
	do("POST", snapshotRoute, session, snapshotBody(current.File), "", 201)

	legacy := do("GET", v1+d+"/fillable-fields", session, "", "", 200)
	if strings.TrimSpace(legacy.Body.String()) != "[]" {
		t.Fatalf("v1 exposed named descriptors: %s", legacy.Body)
	}
	if _, err := p.SetEditableFields(ctx, row.ID, ws.ID, []persistence.BrandEditableField{{NodeID: "r1", Kind: "color", Label: "Legacy box"}}, &user.ID); err != nil {
		t.Fatal(err)
	}
	legacy = do("GET", v1+d+"/fillable-fields", session, "", "", 200)
	fields := do("GET", v2+d+"/fillable-fields", read, "", "", 200)
	if !strings.Contains(legacy.Body.String(), "Legacy box") || strings.Contains(legacy.Body.String(), "variable") ||
		!strings.Contains(fields.Body.String(), "main.box") {
		t.Fatalf("v1 write lost or exposed v2 metadata: %s %s", legacy.Body, fields.Body)
	}
	do("GET", v1+d+"/schema", session, "", "", 404)
	do("PUT", v2+d+"/fillable-fields", read, field, fields.Header().Get("ETag"), 403)
	do("POST", v2+d+"/autofill", session, `{"values":{},"data":{}}`, "", 400)
	do("POST", v2+d+"/autofill", session, `{"data":{"main":{"box":{"alt":"New caption"}}}}`, "", 200)

	loaded, err := p.LoadFile(ctx, row.ID, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := tm.SaveAsTemplate(ctx, user.ID, templates.SaveInput{File: loaded.File, WorkspaceID: ws.ID, Title: "Named", Visibility: "workspace"})
	if err != nil {
		t.Fatal(err)
	}
	foreignID := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO templates (id, owner_id, workspace_id, title, visibility, file, updated_at)
		SELECT $1, owner_id, $2, title, 'PRIVATE', file, now() FROM templates WHERE id=$3`, foreignID, other.ID, saved.ID); err != nil {
		t.Fatal(err)
	}
	do("GET", v2+"/templates/"+foreignID+"/schema", session, "", "", 200)
	do("GET", v2+"/templates/"+foreignID+"/schema", read, "", "", 404)

	path := "/templates/" + saved.ID
	if got := do("GET", v1+path+"/fillable-fields", session, "", "", 200); strings.TrimSpace(got.Body.String()) != "[]" {
		t.Fatalf("v1 custom template projection changed: %s", got.Body)
	}
	tpl := do("GET", v2+path+"/fillable-fields", read, "", "", 200)
	do("PUT", v2+path+"/fillable-fields", session, field, tpl.Header().Get("ETag"), 200)
	do("PUT", v2+path+"/fillable-fields", session, "[]", tpl.Header().Get("ETag"), 409)
	schema := do("GET", v2+path+"/schema", read, "", "", 200)
	if schema.Header().Get("Content-Type") != "application/schema+json" || !strings.Contains(schema.Body.String(), "draft/2020-12/schema") {
		t.Fatalf("unexpected schema response: %s", schema.Body)
	}
	do("POST", v2+path+"/render.pdf", read, "{}", "", 403)

	count := func() int {
		t.Helper()
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM designs WHERE workspace_id=$1", ws.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	do("POST", v2+path+"/render.hyc", export, `{"main":{"photo":{"image":"`+foreignAsset.ID+`"}}}`, "", 422)
	input := `{"main":{"box":{"alt":"Description","interaction":{"action":"open-link","url":"https://example.com/event"}},"photo":{"image":"` + localAsset.ID + `","alt":"New image"}}}`
	for _, test := range []struct{ format, mime, prefix string }{
		{"hyc", "application/json", "{"}, {"pdf", "application/pdf", "%PDF-"},
		{"svg", "image/svg+xml", "<svg"}, {"png", "image/png", "\x89PNG"}, {"jpg", "image/jpeg", "\xff\xd8"},
	} {
		out := do(http.MethodPost, v2+path+"/render."+test.format, export, input, "", 200)
		if out.Header().Get("Content-Type") != test.mime || !strings.HasPrefix(out.Body.String(), test.prefix) {
			t.Fatalf("%s did not render as %s", test.format, test.mime)
		}
		if test.format == "hyc" && (!strings.Contains(out.Body.String(), "https://example.com/event") ||
			!strings.Contains(out.Body.String(), "/api/v1/assets/"+localAsset.ID+"/content")) {
			t.Fatal("the filled HYC did not retain the link or workspace image reference")
		}
		if test.format == "pdf" && !strings.Contains(out.Body.String(), "/Alt ") {
			t.Fatal("the rendered PDF dropped the accessibility description")
		}
	}
	if count() != before {
		t.Fatal("render persisted intermediate designs")
	}
	applied := do("POST", v2+path+"/apply", session, `{"workspaceId":"`+ws.ID+`","data":{"main":{"box":{"alt":"Copy"}}}}`, "", 201)
	var result struct{ DesignID string }
	_ = json.Unmarshal(applied.Body.Bytes(), &result)
	copyRecord, err := p.LoadFile(ctx, result.DesignID, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	newPage := asMap(asSlice(copyRecord.File["pages"])[0])
	newNode := asMap(asSlice(newPage["children"])[0])
	newAction := asMap(asMap(newNode["interaction"])["action"])
	newBinding := bindingRows(copyRecord.File)[newNode["id"].(string)]
	if newPage["id"] == "p1" || newAction["pageId"] != newPage["id"] || newBinding["variable"] != "main.box" {
		t.Fatalf("copy identifiers or variables incorrect: %#v %#v", newAction, newBinding)
	}
	bulk := do("POST", v2+"/designs/bulk-create", session, `{"workspaceId":"`+ws.ID+`","sourceTemplateId":"`+saved.ID+`","dataRows":[{"main":{"box":{"alt":"Batch"}}},{"main":{"box":{"alt":null}}}]}`, "", 200)
	if !strings.Contains(bulk.Body.String(), "main.box.alt") || count() != before+2 {
		t.Fatalf("unexpected batch result: %s", bulk.Body)
	}
}
