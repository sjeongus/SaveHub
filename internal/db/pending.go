package db

import "context"

// PendingChange is a staged configuration edit.
type PendingChange struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	DeviceID  string `json:"device_id"`
	Target    string `json:"target"`
	Payload   string `json:"-"`
	CreatedAt int64  `json:"created_at"`
}

// StagePending records (or replaces) the staged change for a target.
func StagePending(ctx context.Context, q DBTX, kind, deviceID, target, payload string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO pending_changes(kind, device_id, target, payload_json, created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(kind, device_id, target) DO UPDATE SET payload_json=excluded.payload_json, created_at=excluded.created_at`,
		kind, deviceID, target, payload, Now())
	return err
}

// ListPending returns staged changes in the order they were made.
func ListPending(ctx context.Context, q DBTX, deviceID string) ([]PendingChange, error) {
	query := `SELECT id, kind, device_id, target, payload_json, created_at FROM pending_changes`
	var args []any
	if deviceID != "" {
		query += ` WHERE device_id=?`
		args = append(args, deviceID)
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingChange
	for rows.Next() {
		var p PendingChange
		if err := rows.Scan(&p.ID, &p.Kind, &p.DeviceID, &p.Target, &p.Payload, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePending removes one staged change (id > 0) or all of them (id == 0).
func DeletePending(ctx context.Context, q DBTX, id int64) error {
	if id == 0 {
		_, err := q.ExecContext(ctx, `DELETE FROM pending_changes`)
		return err
	}
	_, err := q.ExecContext(ctx, `DELETE FROM pending_changes WHERE id=?`, id)
	return err
}

// DeletePendingGamesOfSystem drops staged per-game edits of one system on a device.
func DeletePendingGamesOfSystem(ctx context.Context, q DBTX, deviceID, systemID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM pending_changes WHERE kind='subscription' AND device_id=?
		AND target IN (SELECT 'game:' || id FROM games WHERE system_id=?)`, deviceID, systemID)
	return err
}
