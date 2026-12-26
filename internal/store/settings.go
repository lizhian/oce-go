package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/lizhian/oce-go/internal/config"
)

func (d *DB) LoadSettings(ctx context.Context, base config.Config) (config.Config, config.Overrides, error) {
	rows, err := d.Read.QueryContext(ctx, "SELECT key,value FROM setting_overrides")
	if err != nil {
		return base, nil, err
	}
	defer rows.Close()
	saved := config.Overrides{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return base, nil, err
		}
		saved[key] = json.RawMessage(value)
	}
	if err := rows.Err(); err != nil {
		return base, nil, err
	}
	c, err := base.ApplySettings(base, saved, nil)
	return c, saved, err
}

func (d *DB) SaveSettings(ctx context.Context, patch config.Overrides) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		for key, raw := range patch {
			var err error
			if string(raw) == "null" {
				_, err = tx.ExecContext(ctx, "DELETE FROM setting_overrides WHERE key=?", key)
			} else {
				_, err = tx.ExecContext(ctx, `INSERT INTO setting_overrides(key,value) VALUES(?,?)
					ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, string(raw))
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}
