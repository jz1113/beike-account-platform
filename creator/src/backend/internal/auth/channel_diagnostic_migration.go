package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"

	"beike.local/cloud/src/backend/internal/common/str"
)

func collectHistoricalCredential(values map[string][]string, channel, purpose, value string) error {
	if values == nil {
		return nil
	}
	keys := []string{value}
	if purpose == ChannelKeyPool {
		if err := json.Unmarshal([]byte(value), &keys); err != nil {
			return errors.New("无法读取旧渠道密钥池")
		}
	}
	values[channel] = append(values[channel], keys...)
	return nil
}

func cleanHistoricalCredentialEchoes(ctx context.Context, tx *sql.Tx, values map[string][]string) error {
	if len(values) == 0 {
		return nil
	}
	matchers := map[string]func(string) string{}
	var unscoped []string
	for id, keys := range values {
		matchers[id] = str.NewCredentialRedactor(keys)
		unscoped = append(unscoped, keys...)
	}
	matchers[""] = str.NewCredentialRedactor(unscoped)
	for _, field := range []struct{ read, write string }{
		{`SELECT rowid,'',failReason FROM ImageTask WHERE rowid>=? AND failReason<>'' ORDER BY rowid LIMIT ?`,
			`UPDATE ImageTask SET failReason=? WHERE rowid=?`},
		{`SELECT rowid,channelId,errorMessage FROM RelayLog WHERE rowid>=? AND errorMessage<>'' ORDER BY rowid LIMIT ?`,
			`UPDATE RelayLog SET errorMessage=? WHERE rowid=?`},
		{`SELECT s.rowid,r.channelId,json_extract(details,'$.Reason') FROM RelaySettlementIntent s
            JOIN Reservation r ON r.id=s.reservationId WHERE s.rowid>=?
			AND CASE WHEN json_valid(details) THEN json_type(details,'$.Reason')='text' AND json_extract(details,'$.Reason')<>'' END
			ORDER BY s.rowid LIMIT ?`, `UPDATE RelaySettlementIntent SET details=json_set(details,'$.Reason',?) WHERE rowid=?`},
	} {
		if err := redactDiagnosticColumn(ctx, tx, field.read, field.write, matchers); err != nil {
			return err
		}
	}
	return nil
}

func redactDiagnosticColumn(ctx context.Context, tx *sql.Tx, read, write string, matchers map[string]func(string) string) error {
	const pageSize = 128
	cursor := int64(math.MinInt64)
	for {
		rows, err := tx.QueryContext(ctx, read, cursor, pageSize)
		if err != nil {
			return err
		}
		count := 0
		type update struct {
			id     int64
			reason string
		}
		var updates []update
		for rows.Next() {
			var channel, original string
			if err := rows.Scan(&cursor, &channel, &original); err != nil {
				rows.Close()
				return err
			}
			if redact := matchers[channel]; redact != nil {
				if clean := redact(original); clean != original {
					updates = append(updates, update{cursor, clean})
				}
			}
			count++
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, row := range updates {
			if _, err := tx.ExecContext(ctx, write, row.reason, row.id); err != nil {
				return err
			}
		}
		if count < pageSize || cursor == math.MaxInt64 {
			return nil
		}
		cursor++
	}
}
