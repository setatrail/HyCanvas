package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrRevisionConflict = errors.New("design changed since it was read")

// SaveNamedSnapshot updates the snapshot and its pending live replay in one transaction.
func (s *Service) SaveNamedSnapshot(ctx context.Context, in AgentEditInput, expected string, file DesignFile) (SnapshotRecord, error) {
	if err := validateForWrite(withID(file, in.DesignID)); err != nil {
		return SnapshotRecord{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return SnapshotRecord{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	scoped := NewService(tx).WithStorage(s.storage)
	design, err := scoped.lockWritableDesign(ctx, in.DesignID, in.WorkspaceID)
	if err != nil {
		return SnapshotRecord{}, err
	}
	if design.CurrentSnapshot == nil || *design.CurrentSnapshot != expected {
		return SnapshotRecord{}, ErrRevisionConflict
	}
	if len(in.Ops) > 0 {
		if _, err := scoped.CreateAgentEdit(ctx, in); err != nil {
			return SnapshotRecord{}, err
		}
	}
	label := "Named template variables"
	snapshot, _, err := scoped.writeSnapshot(ctx, in.DesignID, withID(file, in.DesignID), KindCheckpoint, &label, &in.UserID)
	if err != nil {
		return SnapshotRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SnapshotRecord{}, err
	}
	return toSnapshotRecord(snapshot), nil
}

// lockWritableDesign serializes changes to the head across REST, autosaves and metadata writes.
func (s *Service) lockWritableDesign(ctx context.Context, designID, workspaceID string) (designRow, error) {
	row, err := scanDesign(s.db.QueryRow(ctx, `SELECT `+designCols+` FROM designs
		WHERE id=$1 AND workspace_id=$2 AND deleted_at IS NULL FOR UPDATE`, designID, workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return designRow{}, ErrNotFound
	}
	return row, err
}

// checkNamedReplay protects the saved head until the client snapshot includes
// the pending named operation. The caller holds the design row lock.
func (s *Service) checkNamedReplay(ctx context.Context, designID string, file DesignFile) error {
	meta, _ := file["meta"].(map[string]any)
	raw, _ := meta["agentEditIds"].([]any)
	applied := make([]string, 0, len(raw))
	for _, v := range raw {
		if id, ok := v.(string); ok {
			applied = append(applied, id)
		}
	}
	var missing bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM design_agent_edits
		WHERE design_id=$1 AND status='pending'
		  AND ops @> '[{"op":"applyNamedTemplate"}]'::jsonb
		  AND NOT (id::text = ANY($2::text[]))
	)`, designID, applied).Scan(&missing)
	if err != nil {
		return err
	}
	if missing {
		return ErrRevisionConflict
	}
	return nil
}
