package db

import (
	"context"
	"time"
)

// IgnoredPeer is a Syncthing device the user chose never to manage.
type IgnoredPeer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IgnoredAt int64  `json:"ignored_at"`
}

// ListIgnoredPeers returns ignored Syncthing devices, newest first.
func ListIgnoredPeers(ctx context.Context, q DBTX) ([]IgnoredPeer, error) {
	rows, err := q.QueryContext(ctx, `SELECT device_id, name, ignored_at FROM ignored_peers ORDER BY ignored_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IgnoredPeer{}
	for rows.Next() {
		var p IgnoredPeer
		if err := rows.Scan(&p.ID, &p.Name, &p.IgnoredAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetPeerIgnored adds or removes a Syncthing device from the ignore list.
func SetPeerIgnored(ctx context.Context, q DBTX, id, name string, ignored bool) error {
	if !ignored {
		_, err := q.ExecContext(ctx, `DELETE FROM ignored_peers WHERE device_id=?`, id)
		return err
	}
	_, err := q.ExecContext(ctx, `INSERT INTO ignored_peers(device_id, name, ignored_at) VALUES(?,?,?)
		ON CONFLICT(device_id) DO UPDATE SET name=CASE WHEN excluded.name<>'' THEN excluded.name ELSE ignored_peers.name END`,
		id, name, time.Now().Unix())
	return err
}
