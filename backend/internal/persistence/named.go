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
	var head *string
	err = tx.QueryRow(ctx, `SELECT current_snapshot_id FROM designs
		WHERE id=$1 AND workspace_id=$2 AND deleted_at IS NULL FOR UPDATE`, in.DesignID, in.WorkspaceID).Scan(&head)
	if errors.Is(err, pgx.ErrNoRows) {
		return SnapshotRecord{}, ErrNotFound
	}
	if err != nil {
		return SnapshotRecord{}, err
	}
	if head == nil || *head != expected {
		return SnapshotRecord{}, ErrRevisionConflict
	}
	scoped := NewService(tx).WithStorage(s.storage)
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
