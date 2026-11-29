package store

import "context"

const handoffTicketSchema = `
CREATE TABLE IF NOT EXISTS consumed_handoff_tickets (
	nonce TEXT PRIMARY KEY,
	expires_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_handoff_tickets_expiry ON consumed_handoff_tickets(expires_at);
`

// ConsumeHandoffTicket 在签发方和所有服务实例间原子兑换，过期记录由下一次有效兑换清理。
func (s *Store) ConsumeHandoffTicket(ctx context.Context, nonce string, expiresAt int64) (bool, error) {
	if nonce == "" || expiresAt <= 0 {
		return false, nil
	}
	now := "CAST(strftime('%s','now') AS INTEGER)"
	if s.dialect == DialectPostgres {
		now = "FLOOR(EXTRACT(EPOCH FROM clock_timestamp()))"
	}
	// 票据回执不改变业务数据，不使业务列表缓存失效。
	tx, err := s.db.raw.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	query := `INSERT INTO consumed_handoff_tickets(nonce,expires_at) SELECT ?,? WHERE ? >= ` + now + ` ON CONFLICT(nonce) DO NOTHING`
	result, err := tx.ExecContext(ctx, rebindSQL(s.dialect, query), nonce, expiresAt, expiresAt)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM consumed_handoff_tickets WHERE expires_at < `+now); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
