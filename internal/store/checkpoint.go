package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrMissingChain = errors.New("checkpoint 链不存在（服务端状态丢失）")
	ErrScope        = errors.New("检索必须声明工作集：提供 checkpoint_id 或 added_blobs")
	ErrToken        = errors.New("Invalid checkpoint token format")
)

type Scope struct {
	Workspace  *WorkspaceLabel `json:"-"`
	Checkpoint string          `json:"checkpoint_id"`
	Added      []string        `json:"added_blobs"`
	Deleted    []string        `json:"deleted_blobs"`
}

func chainID(token string) (string, error) {
	id, version, ok := strings.Cut(token, ":")
	if !ok || version == "" || uuid.Validate(id) != nil || strings.Trim(version, "0123456789") != "" {
		return "", fmt.Errorf("%w: %s", ErrToken, token)
	}
	return id, nil
}
func (d *DB) MissingCheckpoint(ctx context.Context, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	id, err := chainID(token)
	if err != nil {
		return true, nil
	}
	var missing bool
	err = d.Read.QueryRowContext(ctx, "SELECT NOT EXISTS (SELECT 1 FROM chains WHERE id=?)", id).Scan(&missing)
	return missing, err
}

func (d *DB) Checkpoint(ctx context.Context, s Scope) (string, error) {
	id := strings.ReplaceAll(uuid.NewString(), "-", "")
	if s.Checkpoint != "" {
		prev, err := chainID(s.Checkpoint)
		if err != nil {
			return "", err
		}
		id = prev
	}
	now := time.Now().UnixMilli()
	version := 1
	err := d.Tx(ctx, func(tx *sql.Tx) error {
		if s.Checkpoint == "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO chains VALUES(?,1,?)", id, now); err != nil {
				return err
			}
		} else {
			err := tx.QueryRowContext(ctx, "UPDATE chains SET version=version+1,updated=? WHERE id=? RETURNING version", now, id).Scan(&version)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrMissingChain
			}
			if err != nil {
				return err
			}
		}
		// Match the SQL upstream: a new chain subtracts deleted names; advancing
		// an existing chain removes first and then adds (add wins on conflict).
		remove := func() error {
			_, err := tx.ExecContext(ctx, "DELETE FROM chain_members WHERE chain=? AND name IN (SELECT value FROM json_each(?))", id, jsonArray(s.Deleted))
			return err
		}
		if s.Checkpoint != "" {
			if err := remove(); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO chain_members SELECT ?,value FROM json_each(?)", id, jsonArray(s.Added)); err != nil {
			return err
		}
		if s.Checkpoint == "" {
			if err := remove(); err != nil {
				return err
			}
		}
		if s.Workspace != nil {
			if err := setLabel(ctx, tx, id, version, *s.Workspace); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "UPDATE blobs SET last_seen=? WHERE name IN (SELECT name FROM chain_members WHERE chain=?)", now, id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id + ":" + strconv.Itoa(version), nil
}

// Resolve returns only ready file IDs. Resolve the logical set before joining
// it to the index so that deletions affect just this query.
func (d *DB) Resolve(ctx context.Context, s Scope) ([]int64, error) {
	var id string
	if s.Checkpoint != "" {
		var err error
		id, err = chainID(s.Checkpoint)
		if err != nil {
			return nil, err
		}
		missing, err := d.MissingCheckpoint(ctx, s.Checkpoint)
		if err != nil {
			return nil, err
		}
		if missing {
			return nil, ErrMissingChain
		}
	} else if len(s.Added) == 0 {
		return nil, ErrScope
	}
	return d.IDs(ctx, `SELECT id FROM blobs WHERE status='ready' AND name IN (
 SELECT name FROM chain_members WHERE chain=? UNION SELECT value FROM json_each(?)
 EXCEPT SELECT value FROM json_each(?)) ORDER BY id`, id, jsonArray(s.Added), jsonArray(s.Deleted))
}
