package aigateway

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

type workbenchChannel struct {
	id, name, protocol, baseURL, keyRef, status string
	priority                                    int
	models                                      []string
}

// 旧工作台以 azhuo.db 保存渠道。渠道导入始终只读，生产主库使用 PostgreSQL 时也可运行。
func readWorkbenchChannels(name string) ([]workbenchChannel, error) {
	if _, err := os.Stat(name); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	full, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(full), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var hasBindings bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='ChannelModelBinding')`).Scan(&hasBindings); err != nil {
		return nil, fmt.Errorf("读取旧工作台渠道库：%w", err)
	}
	bindings := map[string][]string{}
	if hasBindings {
		rows, err := db.Query(`SELECT channelId,canonicalModelId FROM ChannelModelBinding WHERE enabled = 1`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var channel, model string
			if err := rows.Scan(&channel, &model); err != nil {
				return nil, err
			}
			if model != "" {
				bindings[channel] = append(bindings[channel], model)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	rows, err := db.Query(`SELECT id,name,protocol,baseUrl,COALESCE(apiKeysEncrypted,''),priority,status FROM RelayChannel ORDER BY priority DESC`)
	if err != nil {
		return nil, fmt.Errorf("读取旧工作台 RelayChannel：%w", err)
	}
	defer rows.Close()
	var channels []workbenchChannel
	for rows.Next() {
		var c workbenchChannel
		if err := rows.Scan(&c.id, &c.name, &c.protocol, &c.baseURL, &c.keyRef, &c.priority, &c.status); err != nil {
			return nil, err
		}
		c.models = bindings[c.id]
		channels = append(channels, c)
	}
	return channels, rows.Err()
}
