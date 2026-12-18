package engine

import (
	"context"
	"database/sql"

	"savehub/internal/db"
	"savehub/internal/formats"
)

// BackfillStateLineages moves state revisions recorded before format
// lineages existed (core "mgba") into their lineage ("mgba@mgba-gba-v11"),
// reading each snapshot from history. Idempotent; safe to run at every start.
func (e *Engine) BackfillStateLineages(ctx context.Context) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.store.DB.QueryContext(ctx, `SELECT sha256, game_id, core_name, slot, storage_path FROM save_revisions
		WHERE save_type='state' AND core_name != '' AND instr(core_name, '@') = 0`)
	if err != nil {
		return 0, err
	}
	type rev struct {
		sha, game, core, path string
		slot                  int
	}
	var revs []rev
	for rows.Next() {
		var r rev
		if rows.Scan(&r.sha, &r.game, &r.core, &r.slot, &r.path) == nil {
			revs = append(revs, r)
		}
	}
	rows.Close()
	moved := 0
	for _, r := range revs {
		data, err := e.vault.ReadFile(r.path)
		if err != nil {
			continue
		}
		f := formats.StateFormat(data)
		if f == "" {
			continue
		}
		nc := db.WithFormat(r.core, f)
		err = e.store.InTx(ctx, func(tx *sql.Tx) error {
			for _, q := range []string{
				`UPDATE OR IGNORE save_revisions SET core_name=? WHERE sha256=? AND game_id=? AND save_type='state' AND core_name=? AND slot=?`,
				`UPDATE OR IGNORE active_saves SET core_name=? WHERE active_sha256=? AND game_id=? AND save_type='state' AND core_name=? AND slot=?`,
				`UPDATE OR IGNORE device_sync_state SET core_name=? WHERE last_synced_sha256=? AND game_id=? AND save_type='state' AND core_name=? AND slot=?`,
				`UPDATE device_path_state SET core_name=? WHERE canonical_sha256=? AND game_id=? AND save_type='state' AND core_name=? AND slot=?`,
				`UPDATE conflicts SET core_name=? WHERE incoming_sha256=? AND game_id=? AND save_type='state' AND core_name=? AND slot=?`,
			} {
				if _, err := tx.ExecContext(ctx, q, nc, r.sha, r.game, r.core, r.slot); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return moved, err
		}
		moved++
	}
	if moved > 0 {
		e.log.Info("moved save states into format lineages", "revisions", moved)
	}
	return moved, nil
}
