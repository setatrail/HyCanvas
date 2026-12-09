package templates

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrRevisionConflict = errors.New("template changed since it was read")

type NamedSource struct {
	File        map[string]any
	Title       string
	WorkspaceID string
	Revision    string
}

func (s *Service) GetNamedSource(ctx context.Context, userID, keyWorkspace, id string, write bool) (NamedSource, error) {
	if seed, ok := findSeed(id); ok {
		if write {
			return NamedSource{}, ErrForbidden
		}
		t := seed.toTemplate()
		var file map[string]any
		if err := json.Unmarshal(seed.File, &file); err != nil {
			return NamedSource{}, err
		}
		AddSeedFields(file, t.FillableFields)
		return NamedSource{File: file, Title: t.Title, WorkspaceID: keyWorkspace, Revision: "builtin"}, nil
	}
	row, err := s.getRow(ctx, id)
	if err != nil {
		return NamedSource{}, err
	}
	ws := ""
	if row.WorkspaceID != nil {
		ws = *row.WorkspaceID
	}
	if keyWorkspace != "" && keyWorkspace != ws || !s.canSee(ctx, userID, row) ||
		ws != "" && s.access.AssertMember(ctx, userID, ws, "viewer") != nil {
		return NamedSource{}, ErrNotFound
	}
	if write && userID != row.OwnerID &&
		(row.Visibility != "workspace" || ws == "" || s.access.AssertMember(ctx, userID, ws, "member") != nil) {
		return NamedSource{}, ErrForbidden
	}
	var file map[string]any
	if err := json.Unmarshal(row.File, &file); err != nil {
		return NamedSource{}, err
	}
	return NamedSource{file, row.Title, ws, row.UpdatedAt.UTC().Format(isoRevision)}, nil
}

const isoRevision = "2006-01-02T15:04:05.000"

func (s *Service) SaveNamedFile(ctx context.Context, id, revision string, file map[string]any) (string, error) {
	raw, err := json.Marshal(file)
	if err != nil {
		return "", err
	}
	expected, err := time.Parse(isoRevision, revision)
	if err != nil {
		return "", ErrRevisionConflict
	}
	row, err := scanTemplate(s.db.QueryRow(ctx, `UPDATE templates
		SET file=$1, updated_at=GREATEST(clock_timestamp()::timestamp, updated_at+interval '1 millisecond')
		WHERE id=$2 AND updated_at=$3 RETURNING `+tmplCols, raw, id, expected))
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrRevisionConflict
	}
	if err != nil {
		return "", err
	}
	return row.UpdatedAt.UTC().Format(isoRevision), nil
}

// AddSeedFields normalizes seed metadata before a template is copied.
func AddSeedFields(file map[string]any, seedFields []any) {
	if len(seedFields) == 0 || file == nil {
		return
	}
	meta := asObj(file["meta"])
	if meta == nil {
		meta = map[string]any{}
		file["meta"] = meta
	}
	current := asArr(meta["brandEditableFields"])
	for _, field := range seedFields {
		id := asStr(asObj(field)["nodeId"])
		if id != "" && !slices.ContainsFunc(current, func(row any) bool { return asObj(row)["nodeId"] == id }) {
			current = append(current, field)
		}
	}
	meta["brandEditableFields"] = current
}
