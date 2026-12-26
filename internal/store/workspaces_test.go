package store

import (
	"errors"
	"github.com/lizhian/oce-go/internal/chunking"
	"strings"
	"testing"
)

func TestWorkspaceInventory(t *testing.T) {
	ctx := t.Context()
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gen, err := db.BeginGeneration(ctx, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Activate(ctx, gen, false); err != nil {
		t.Fatal(err)
	}
	names, ids, err := db.Ingest(ctx, []Upload{{"src/Foo.go", "package x"}, {"draft.txt", "pending"}, {"fail.txt", "error"}, {"img", "a\x00b"}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Blob(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	hits := Locate(b, []chunking.Chunk{{Start: 1, End: 1, Content: "package x"}})
	if err = db.CommitChunks(ctx, gen.ID, b, hits, unitBatch(hits[0].ID), false, true); err != nil {
		t.Fatal(err)
	}
	next, err := db.BeginGeneration(ctx, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.CommitChunks(ctx, next.ID, b, hits, unitBatch(hits[0].ID), true, false); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Failed(ctx, ids[2], 1, errors.New("unavailable")); err != nil {
		t.Fatal(err)
	}
	token, err := db.Checkpoint(ctx, Scope{Added: append(names, "not-uploaded")})
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := strings.Cut(token, ":")
	empty, err := db.Checkpoint(ctx, Scope{})
	if err != nil {
		t.Fatal(err)
	}
	label := WorkspaceLabel{"checkout", "feat/测试", "/dev/one"}
	token2, err := db.Checkpoint(ctx, Scope{Added: names[:1], Workspace: &label})
	if err != nil {
		t.Fatal(err)
	}
	get := func() WorkspaceIndex {
		t.Helper()
		list, err := db.Workspaces(ctx, gen.ID)
		if err != nil || len(list) != 3 {
			t.Fatal(list, err)
		}
		var current WorkspaceIndex
		for _, w := range list {
			switch w.Chain + ":1" {
			case token:
				current = w
			case token2:
				if w.Total != 1 || w.Chunks != 1 || w.WorkspaceLabel != label {
					t.Fatal(w)
				}
			case empty:
				if w.Total != 0 || w.Missing != 0 || w.Chunks != 0 {
					t.Fatal(w)
				}
			}
		}
		return current
	}
	w := get()
	if w.Total != 5 || w.Ready != 1 || w.Skipped != 1 || w.PathPending != 1 || w.Failed != 1 || w.Pending != 1 || w.Chunks != 1 || w.Missing != 1 || w.BoundVersion != 0 {
		t.Fatal(w)
	}
	for status, count := range map[string]int{"": 5, "ready": 1, "error": 1, "missing": 1, "skipped": 1, "path_pending": 1, "pending": 1} {
		files, n, err := db.WorkspaceFiles(ctx, gen.ID, id, status, "", 0, 1)
		if err != nil || n != count || len(files) != 1 {
			t.Fatal(status, n, files, err)
		}
	}
	files, n, err := db.WorkspaceFiles(ctx, gen.ID, id, "", "foo", 0, 50)
	if err != nil || n != 1 || len(files) != 1 || files[0].Chunks != 1 || !files[0].PathPending {
		t.Fatal(files, n, err)
	}
	if _, n, err = db.WorkspaceFiles(ctx, gen.ID, id, "", "%", 0, 50); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err = db.LabelWorkspace(ctx, id, 1, label); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.Updated != w.Updated || got.WorkspaceLabel != label || got.BoundVersion != 1 {
		t.Fatal(got)
	}
	if _, err = db.Checkpoint(ctx, Scope{Checkpoint: token, Deleted: names[:1]}); err != nil {
		t.Fatal(err)
	}
	if err = db.LabelWorkspace(ctx, id, 1, label); !errors.Is(err, ErrWorkspaceChanged) {
		t.Fatal(err)
	}
	if got := get(); got.Total != 4 || got.Chunks != 0 || got.WorkspaceLabel != label || got.BoundVersion != 1 || got.Version != 2 {
		t.Fatal(got)
	}
	other := label
	other.Branch = "main"
	if _, err = db.Checkpoint(ctx, Scope{Checkpoint: token, Workspace: &other}); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.Branch != "main" || got.BoundVersion != 3 {
		t.Fatal(got)
	}
	if _, err = db.Write.Exec("DELETE FROM chains WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if err = db.Read.QueryRow("SELECT count(*) FROM workspace_labels WHERE chain=?", id).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
