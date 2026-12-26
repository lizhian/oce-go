package store

import (
	"context"
	"database/sql"
	"errors"
)

type WorkspaceLabel struct {
	Project  string `json:"project"`
	Branch   string `json:"branch"`
	Worktree string `json:"worktree"`
}

type WorkspaceIndex struct {
	WorkspaceLabel
	Chain        string `json:"chain"`
	Version      int    `json:"version"`
	BoundVersion int    `json:"bound_version"`
	Updated      int64  `json:"updated"`
	Total        int    `json:"total"`
	Ready        int    `json:"ready"`
	Pending      int    `json:"pending"`
	Failed       int    `json:"failed"`
	Missing      int    `json:"missing"`
	Skipped      int    `json:"skipped"`
	Chunks       int    `json:"chunks"`
	PathPending  int    `json:"path_pending"`
}

type WorkspaceFile struct {
	Name        string `json:"blob_name"`
	Path        string `json:"path"`
	Status      string `json:"status"`
	Kind        string `json:"kind"`
	Chunks      int    `json:"chunks"`
	Retries     int    `json:"retries"`
	PathPending bool   `json:"path_pending"`
}

var ErrWorkspaceChanged = errors.New("工作区已更新，请刷新后重试")

func setLabel(ctx context.Context, tx *sql.Tx, chain string, version int, label WorkspaceLabel) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO workspace_labels(chain,project,branch,worktree,bound_version) VALUES(?,?,?,?,?)
 ON CONFLICT(chain) DO UPDATE SET project=excluded.project,branch=excluded.branch,
 worktree=excluded.worktree,bound_version=excluded.bound_version`, chain, label.Project, label.Branch, label.Worktree, version)
	return err
}

// Labelling an existing checkpoint must not refresh the GC clock or its membership.
func (d *DB) LabelWorkspace(ctx context.Context, chain string, version int, label WorkspaceLabel) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		var current int
		if err := tx.QueryRowContext(ctx, "SELECT version FROM chains WHERE id=?", chain).Scan(&current); err != nil {
			return err
		}
		if current != version {
			return ErrWorkspaceChanged
		}
		return setLabel(ctx, tx, chain, current, label)
	})
}

// Count each chain member once, including names that have no blob yet.
// A ready non-text blob is acknowledged by the protocol but never indexed.
const workspaceMembers = `SELECT m.chain,m.name,b.id,b.path,b.kind,b.retries,b.path_pending,
 CASE WHEN b.id IS NULL OR b.status='deleting' THEN 'missing'
      WHEN b.kind!='text' THEN 'skipped' ELSE b.status END AS state
 FROM chain_members m LEFT JOIN blobs b ON b.name=m.name`

const workspaceChunks = `(SELECT count(*) FROM blob_chunks bc WHERE bc.gen=? AND bc.file_id=f.id AND f.state='ready')`

func (d *DB) Workspaces(ctx context.Context, gen string) ([]WorkspaceIndex, error) {
	rows, err := d.Read.QueryContext(ctx, `WITH members AS (`+workspaceMembers+`)
 SELECT c.id,c.version,c.updated,coalesce(l.project,''),coalesce(l.branch,''),coalesce(l.worktree,''),coalesce(l.bound_version,0),
 count(f.name),count(*) FILTER(WHERE f.state='ready'),count(*) FILTER(WHERE f.state='pending'),
 count(*) FILTER(WHERE f.state='error'),count(*) FILTER(WHERE f.state='missing'),count(*) FILTER(WHERE f.state='skipped'),
 sum(`+workspaceChunks+`),count(*) FILTER(WHERE f.state='ready' AND f.path_pending=1)
 FROM chains c LEFT JOIN workspace_labels l ON l.chain=c.id
 LEFT JOIN members f ON f.chain=c.id GROUP BY c.id ORDER BY c.updated DESC,c.id`, gen)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []WorkspaceIndex{}
	for rows.Next() {
		var w WorkspaceIndex
		if err = rows.Scan(&w.Chain, &w.Version, &w.Updated, &w.Project, &w.Branch, &w.Worktree, &w.BoundVersion, &w.Total, &w.Ready, &w.Pending, &w.Failed, &w.Missing, &w.Skipped, &w.Chunks, &w.PathPending); err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

func (d *DB) WorkspaceFiles(ctx context.Context, gen, chain, filter, search string, offset, limit int) ([]WorkspaceFile, int, error) {
	tx, err := d.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM chains WHERE id=?", chain).Scan(&exists); err != nil {
		return nil, 0, err
	}
	from := ` FROM (` + workspaceMembers + ` WHERE m.chain=?) f WHERE 1=1`
	args := []any{chain}
	if filter == "path_pending" {
		from += " AND f.state='ready' AND f.path_pending=1"
	} else if filter != "" {
		from += " AND f.state=?"
		args = append(args, filter)
	}
	if search != "" {
		from += " AND instr(lower(coalesce(f.path,f.name)),lower(?))>0"
		args = append(args, search)
	}
	var total int
	if err = tx.QueryRowContext(ctx, "SELECT count(*)"+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := `SELECT f.name,coalesce(f.path,''),f.state,coalesce(f.kind,''),coalesce(f.retries,0),coalesce(f.path_pending,0),` + workspaceChunks + from + " ORDER BY f.path,f.name LIMIT ? OFFSET ?"
	rows, err := tx.QueryContext(ctx, query, append(append([]any{gen}, args...), limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := []WorkspaceFile{}
	for rows.Next() {
		var f WorkspaceFile
		if err = rows.Scan(&f.Name, &f.Path, &f.Status, &f.Kind, &f.Retries, &f.PathPending, &f.Chunks); err != nil {
			return nil, 0, err
		}
		list = append(list, f)
	}
	return list, total, rows.Err()
}

// ReadyFiles returns ready blob IDs across all blobs when chain is empty, or
// restricted to the given checkpoint chain.
func (d *DB) ReadyFiles(ctx context.Context, chain string) ([]int64, error) {
	if chain == "" {
		return d.IDs(ctx, "SELECT id FROM blobs WHERE status='ready' ORDER BY id")
	}
	tx, err := d.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM chains WHERE id=?)", chain).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrMissingChain
	}
	rows, err := tx.QueryContext(ctx, `SELECT b.id FROM blobs b JOIN chain_members m ON m.name=b.name
 WHERE m.chain=? AND b.status='ready' ORDER BY b.id`, chain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
