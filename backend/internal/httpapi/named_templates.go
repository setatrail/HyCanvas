package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	_ "golang.org/x/image/webp"

	"hycanvas/backend/internal/brand"
	"hycanvas/backend/internal/bulkcreate"
	"hycanvas/backend/internal/persistence"
	"hycanvas/backend/internal/render"
	"hycanvas/backend/internal/templates"
)

const namedBodyLimit = 2 << 20

func mountNamedTemplates(r chi.Router, d Deps) {
	r.Route("/api/v2", func(r chi.Router) {
		r.Use(requireAuth(d.Accounts))
		r.Use(middleware.Timeout(30 * time.Second))
		for _, resource := range []string{"designs", "templates"} {
			target := "/" + resource + "/{id}"
			r.Get(target+"/fillable-fields", namedFields(d, resource, false))
			r.Put(target+"/fillable-fields", namedFields(d, resource, false))
			r.Get(target+"/schema", namedFields(d, resource, true))
		}
		r.Post("/designs/{id}/autofill", namedAutofill(d))
		r.Post("/designs/bulk-create", namedBulk(d))
		r.Post("/templates/{id}/apply", namedApply(d))
		for _, format := range []string{"hyc", "pdf", "svg", "png", "jpg"} {
			r.Post("/templates/{id}/render."+format, namedRender(d, format))
		}
	})
}

func decodeNamed(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, namedBodyLimit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil {
		if trailing := decoder.Decode(new(any)); trailing == io.EOF {
			return true
		} else {
			err = trailing
		}
	}
	var over *http.MaxBytesError
	if errors.As(err, &over) {
		problemWithCode(w, r, http.StatusRequestEntityTooLarge, "Content Too Large", "named template request exceeds 2 MiB", "named_request_too_large")
	} else {
		problemWithCode(w, r, http.StatusBadRequest, "Bad Request", "body does not match the v2 request", "named_request_invalid")
	}
	return false
}

func namedProblem(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *bulkcreate.NamedError
	switch {
	case errors.As(err, &invalid):
		problemWithCode(w, r, http.StatusUnprocessableEntity, "Unprocessable Entity", invalid.Error(), "named_template_invalid")
	case errors.Is(err, persistence.ErrRevisionConflict), errors.Is(err, templates.ErrRevisionConflict):
		problemWithCode(w, r, http.StatusConflict, "Conflict", "reload the current revision and retry", "named_template_conflict")
	case errors.Is(err, templates.ErrNotFound), errors.Is(err, templates.ErrForbidden):
		templatesProblem(w, r, err)
	case errors.Is(err, errForbidden):
		authProblem(w, r, err)
	default:
		persistenceProblem(w, r, err)
	}
}

func keyWorkspace(r *http.Request) string {
	if key := apiKeyFrom(r.Context()); key != nil {
		return key.WorkspaceID
	}
	return ""
}

func namedDesign(r *http.Request, d Deps, id, role string) (templates.NamedSource, error) {
	ws, err := authorizeDesign(r, d.Persistence, d.Accounts, id, role)
	if err != nil {
		return templates.NamedSource{}, err
	}
	if key := keyWorkspace(r); key != "" && key != ws {
		return templates.NamedSource{}, persistence.ErrNotFound
	}
	loaded, err := d.Persistence.LoadFile(r.Context(), id, ws)
	if err != nil {
		return templates.NamedSource{}, err
	}
	rev := ""
	if loaded.Record.CurrentSnapshot != nil {
		rev = *loaded.Record.CurrentSnapshot
	}
	return templates.NamedSource{File: loaded.File, Title: loaded.Record.Title, WorkspaceID: ws, Revision: rev}, nil
}

func namedFields(d Deps, resource string, schema bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		write := r.Method == http.MethodPut
		design := resource == "designs"
		u := userFrom(r.Context()).ID
		var src templates.NamedSource
		var err error
		if design {
			role := "viewer"
			if write {
				role = "member"
			}
			src, err = namedDesign(r, d, id, role)
		} else {
			src, err = d.Templates.GetNamedSource(r.Context(), u, keyWorkspace(r), id, write)
		}
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		if !write && !schema && r.URL.Query().Get("capabilities") == "true" {
			writeJSON(w, http.StatusOK, bulkcreate.NamedCapabilities())
			return
		}
		if write {
			if r.Header.Get("If-Match") != strconv.Quote(src.Revision) {
				namedProblem(w, r, persistence.ErrRevisionConflict)
				return
			}
			var fields []bulkcreate.NamedField
			if !decodeNamed(w, r, &fields) {
				return
			}
			if fields == nil {
				namedProblem(w, r, &bulkcreate.NamedError{Path: "fields", Message: "expected a descriptor array"})
				return
			}
			next, plan, err := bulkcreate.ReplaceNamed(src.File, fields)
			if err == nil {
				if design {
					src.Revision, err = saveNamedDesign(r, d, id, src, next)
				} else {
					src.Revision, err = d.Templates.SaveNamedFile(r.Context(), id, src.Revision, next)
				}
			}
			if err != nil {
				namedProblem(w, r, err)
				return
			}
			w.Header().Set("ETag", strconv.Quote(src.Revision))
			writeJSON(w, http.StatusOK, plan.Fields)
			return
		}
		plan, err := bulkcreate.PlanNamed(src.File)
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		w.Header().Set("ETag", strconv.Quote(src.Revision))
		if !schema {
			writeJSON(w, http.StatusOK, plan.Fields)
			return
		}
		out, err := plan.Schema(src.Title)
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/schema+json")
		_ = json.NewEncoder(w).Encode(out)
	}
}

func saveNamedDesign(r *http.Request, d Deps, id string, src templates.NamedSource, file map[string]any) (string, error) {
	ctx, user := r.Context(), userFrom(r.Context()).ID
	unlock := lockDesignEdits(id)
	defer unlock()
	// A newer live journal has to be materialized before using the saved base.
	if updated, err := d.Persistence.SnapshotFoldedUpdateLog(ctx, id); err != nil {
		return "", err
	} else if updated {
		return "", persistence.ErrRevisionConflict
	}
	if d.Brand != nil {
		if err := d.Brand.ValidateSnapshot(ctx, id, src.WorkspaceID, user, file); err != nil {
			if errors.Is(err, brand.ErrBrandLocked) {
				return "", &bulkcreate.NamedError{Path: "design", Message: "design violates a brand lock"}
			}
			return "", err
		}
	}
	if reflect.DeepEqual(src.File, file) {
		return src.Revision, nil
	}
	in := persistence.AgentEditInput{ID: uuid.NewString(), DesignID: id, WorkspaceID: src.WorkspaceID, UserID: user}
	if key := apiKeyFrom(ctx); key != nil {
		in.KeyID = key.ID
	}
	patch, err := namedReplayPatch(src.File, file)
	if err != nil {
		return "", err
	}
	if d.Realtime != nil {
		in.Ops, err = json.Marshal([]namedReplayOp{patch})
		if err != nil {
			return "", err
		}
		markNamedEdit(file, in.ID)
	}
	snap, err := d.Persistence.SaveNamedSnapshot(ctx, in, src.Revision, file)
	if err != nil {
		return "", err
	}
	if d.Realtime != nil {
		d.Realtime.BroadcastEvent(id, map[string]any{"t": "agentEdit", "editId": in.ID})
	}
	return snap.ID, nil
}

func resolveNamedImage(ctx context.Context, d Deps, ws string) bulkcreate.ResolveImage {
	cache := map[string]bulkcreate.NamedImage{}
	return func(id string) (bulkcreate.NamedImage, error) {
		if asset, ok := cache[id]; ok {
			return asset, nil
		}
		if ws == "" || d.Uploads == nil {
			return bulkcreate.NamedImage{}, errors.New("no asset workspace")
		}
		rc, _, mime, err := d.Uploads.OpenContentInWorkspace(ctx, ws, id)
		if err != nil {
			return bulkcreate.NamedImage{}, err
		}
		defer rc.Close()
		config, format, err := image.DecodeConfig(io.LimitReader(rc, 4<<20))
		if err != nil {
			return bulkcreate.NamedImage{}, err
		}
		if config.Width > 16000 || config.Height > 16000 || int64(config.Width)*int64(config.Height) > 40_000_000 {
			return bulkcreate.NamedImage{}, errors.New("image too large")
		}
		if mime != "image/"+format {
			return bulkcreate.NamedImage{}, errors.New("asset MIME type does not match the image")
		}
		asset := bulkcreate.NamedImage{URL: d.Uploads.AssetURL(id), MIME: mime, Width: config.Width, Height: config.Height}
		cache[id] = asset
		return asset, nil
	}
}

func namedAutofill(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		var body struct {
			Data map[string]any `json:"data"`
		}
		if !decodeNamed(w, r, &body) {
			return
		}
		if body.Data == nil {
			namedProblem(w, r, &bulkcreate.NamedError{Path: "data", Message: "expected a named data object"})
			return
		}
		src, err := namedDesign(r, d, id, "member")
		if err == nil && r.Header.Get("If-Match") != "" && r.Header.Get("If-Match") != strconv.Quote(src.Revision) {
			err = persistence.ErrRevisionConflict
		}
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		plan, err := bulkcreate.PlanNamed(src.File)
		if err == nil {
			var file map[string]any
			file, _, err = plan.Apply(src.File, body.Data, resolveNamedImage(r.Context(), d, src.WorkspaceID))
			if err == nil {
				_, err = saveNamedDesign(r, d, id, src, file)
			}
		}
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"designId": id})
	}
}

func checkNamedDestination(r *http.Request, d Deps, ws string) error {
	if ws == "" {
		return &bulkcreate.NamedError{Path: "workspaceId", Message: "destination workspace is required"}
	}
	if key := keyWorkspace(r); key != "" && key != ws ||
		d.Accounts.AssertMember(r.Context(), userFrom(r.Context()).ID, ws, "member") != nil {
		return errForbidden
	}
	return nil
}

func namedApply(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			WorkspaceID string          `json:"workspaceId"`
			Data        json.RawMessage `json:"data"`
		}
		if !decodeNamed(w, r, &body) {
			return
		}
		if err := checkNamedDestination(r, d, body.WorkspaceID); err != nil {
			namedProblem(w, r, err)
			return
		}
		id, user := chi.URLParam(r, "id"), userFrom(r.Context()).ID
		src, err := d.Templates.GetNamedSource(r.Context(), user, keyWorkspace(r), id, false)
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		file := src.File
		if len(body.Data) != 0 {
			var data map[string]any
			if err := json.Unmarshal(body.Data, &data); err != nil || data == nil {
				namedProblem(w, r, &bulkcreate.NamedError{Path: "data", Message: "expected a named data object"})
				return
			}
			plan, err := bulkcreate.PlanNamed(src.File)
			if err == nil {
				file, _, err = plan.Apply(src.File, data, resolveNamedImage(r.Context(), d, body.WorkspaceID))
			}
			if err != nil {
				namedProblem(w, r, err)
				return
			}
		}
		rec, err := d.Persistence.Create(r.Context(), body.WorkspaceID, src.Title, templates.DeepCopyForNew(file), &user)
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"designId": rec.ID})
	}
}

type namedBulkInput struct {
	WorkspaceID      string           `json:"workspaceId"`
	SourceTemplateID string           `json:"sourceTemplateId"`
	SourceDesignID   string           `json:"sourceDesignId"`
	TitlePattern     string           `json:"titlePattern"`
	DataRows         []map[string]any `json:"dataRows"`
}

func namedBulk(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body namedBulkInput
		if !decodeNamed(w, r, &body) {
			return
		}
		if (body.SourceTemplateID == "") == (body.SourceDesignID == "") || len(body.DataRows) == 0 {
			namedProblem(w, r, &bulkcreate.NamedError{Path: "dataRows", Message: "provide one source and at least one row"})
			return
		}
		if err := checkNamedDestination(r, d, body.WorkspaceID); err != nil {
			namedProblem(w, r, err)
			return
		}
		ctx, user := r.Context(), userFrom(r.Context()).ID
		var src templates.NamedSource
		var err error
		if body.SourceDesignID != "" {
			src, err = namedDesign(r, d, body.SourceDesignID, "viewer")
		} else {
			src, err = d.Templates.GetNamedSource(ctx, user, keyWorkspace(r), body.SourceTemplateID, false)
		}
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		plan, err := bulkcreate.PlanNamed(src.File)
		if err == nil {
			_, err = plan.Schema(src.Title)
		}
		if err != nil {
			namedProblem(w, r, err)
			return
		}
		result := bulkcreate.Result{Created: []bulkcreate.CreatedDesign{}, Skipped: []bulkcreate.SkippedRow{}, RequestedRows: len(body.DataRows), Truncated: len(body.DataRows) > bulkcreate.RowCap}
		resolve := resolveNamedImage(ctx, d, body.WorkspaceID)
		for index, row := range body.DataRows[:min(len(body.DataRows), bulkcreate.RowCap)] {
			if row == nil {
				result.Skipped = append(result.Skipped, bulkcreate.SkippedRow{Row: index, Reason: "expected a named data object"})
				continue
			}
			if ctx.Err() != nil {
				result.Skipped = append(result.Skipped, bulkcreate.SkippedRow{Row: index, Reason: "request timed out"})
				continue
			}
			file, titles, err := plan.Apply(src.File, row, resolve)
			if err != nil {
				result.Skipped = append(result.Skipped, bulkcreate.SkippedRow{Row: index, Reason: err.Error()})
				continue
			}
			title := plan.RenderTitle(body.TitlePattern, titles, src.Title, index)
			rec, err := d.Persistence.Create(ctx, body.WorkspaceID, title, templates.DeepCopyForNew(file), &user)
			if err != nil {
				result.Skipped = append(result.Skipped, bulkcreate.SkippedRow{Row: index, Reason: "create failed"})
				continue
			}
			result.Created = append(result.Created, bulkcreate.CreatedDesign{ID: rec.ID, Title: title})
		}
		writeJSON(w, http.StatusOK, result)
	}
}

var namedRenderSlots = make(chan struct{}, 2)

func namedRender(d Deps, format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const maxRenderBytes = 32 << 20
		select {
		case namedRenderSlots <- struct{}{}:
		default:
			w.Header().Set("Retry-After", "5")
			problemWithCode(w, r, http.StatusTooManyRequests, "Too Many Requests", "template render capacity is busy", "named_render_busy")
			return
		}
		var payload map[string]any
		if !decodeNamed(w, r, &payload) {
			<-namedRenderSlots
			return
		}
		if payload == nil {
			<-namedRenderSlots
			namedProblem(w, r, &bulkcreate.NamedError{Path: "data", Message: "expected a named data object"})
			return
		}
		type outcome struct {
			data []byte
			mime string
			err  error
		}
		id := chi.URLParam(r, "id")
		done := make(chan outcome, 1)
		go func() {
			defer func() { <-namedRenderSlots }()
			defer func() {
				if recover() != nil {
					done <- outcome{err: errors.New("template render failed")}
				}
			}()
			src, err := d.Templates.GetNamedSource(r.Context(), userFrom(r.Context()).ID, keyWorkspace(r), id, false)
			if err != nil {
				done <- outcome{err: err}
				return
			}
			data, mime, err := renderNamedFile(r, d, src, payload, format)
			done <- outcome{data, mime, err}
		}()
		select {
		case result := <-done:
			if result.err != nil {
				namedProblem(w, r, result.err)
				return
			}
			if len(result.data) > maxRenderBytes {
				namedProblem(w, r, &bulkcreate.NamedError{Path: "render", Message: "render exceeds the output limit"})
				return
			}
			w.Header().Set("Content-Type", result.mime)
			_, _ = w.Write(result.data)
		case <-r.Context().Done():
			problemWithCode(w, r, http.StatusGatewayTimeout, "Gateway Timeout", "template rendering timed out", "named_render_timeout")
		}
	}
}

func renderNamedFile(r *http.Request, d Deps, src templates.NamedSource, payload map[string]any, format string) ([]byte, string, error) {
	plan, err := bulkcreate.PlanNamed(src.File)
	if err != nil {
		return nil, "", err
	}
	file, _, err := plan.Apply(src.File, payload, resolveNamedImage(r.Context(), d, src.WorkspaceID))
	if err != nil {
		return nil, "", err
	}
	if format == "hyc" {
		raw, err := json.Marshal(file)
		return raw, "application/json", err
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
	}
	pages, _ := file["pages"].([]any)
	if err != nil || page < 0 || page >= len(pages) {
		return nil, "", &bulkcreate.NamedError{Path: "page", Message: "page index out of range"}
	}
	pg, _ := pages[page].(map[string]any)
	width, _ := pg["width"].(float64)
	height, _ := pg["height"].(float64)
	if width <= 0 || height <= 0 || width > 8000 || height > 8000 || width*height > 16_000_000 {
		return nil, "", &bulkcreate.NamedError{Path: "page", Message: "page dimensions exceed rendering limits"}
	}
	remaining := int64(32 << 20)
	var fetch assetContent
	if d.Uploads != nil && src.WorkspaceID != "" {
		fetch = func(id string) ([]byte, string, error) {
			rc, size, mime, err := d.Uploads.OpenContentInWorkspace(r.Context(), src.WorkspaceID, id)
			if err != nil {
				return nil, "", err
			}
			defer rc.Close()
			if size > remaining {
				return nil, "", errors.New("render asset budget exceeded")
			}
			data, err := io.ReadAll(io.LimitReader(rc, remaining+1))
			if int64(len(data)) > remaining {
				return nil, "", errors.New("render asset budget exceeded")
			}
			remaining -= int64(len(data))
			return data, mime, err
		}
	}
	if format == "pdf" {
		var images render.ImageSource
		if fetch != nil {
			images = func(id string) ([]byte, bool) {
				data, _, err := fetch(id)
				return data, err == nil && len(data) != 0
			}
		}
		raw, err := render.ToPDF(render.Design(file), page, images)
		return raw, "application/pdf", namedRenderError(err)
	}
	// The existing embedder visits every page. Only the rendered page needs assets.
	file["pages"] = []any{pages[page]}
	file = embedDesignFileAssets(fetch, file)
	switch format {
	case "svg":
		out, err := render.ToSVG(render.Design(file), 0)
		return []byte(out), "image/svg+xml", namedRenderError(err)
	case "png":
		out, err := render.ToPNG(render.Design(file), 0, 1)
		return out, "image/png", namedRenderError(err)
	default:
		out, err := render.ToJPEG(render.Design(file), 0, 1, 90)
		return out, "image/jpeg", namedRenderError(err)
	}
}

func namedRenderError(err error) error {
	if err != nil {
		return &bulkcreate.NamedError{Path: "render", Message: "the requested page could not be rendered"}
	}
	return nil
}
