package engine

import (
	"errors"
	"testing"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
)

func TestLegacyRefusalAndOfflineChecks(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg.RedisURL = ""
	cfg.Embed.Dimensions = 2
	cfg.Monitoring.Enabled = false
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old, err := db.BeginGeneration(ctx, `{"Dimensions":2,"Format":"cast-1.14.3-v1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Activate(ctx, old, false); err != nil {
		t.Fatal(err)
	}
	names, ids, err := db.Ingest(ctx, []store.Upload{{Path: "a.go", Content: "package a"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Open(ctx, cfg, db, &native.Libraries{}); !errors.Is(err, ErrReindex) {
		t.Fatalf("old storage accepted: %v", err)
	}
	active, err := db.Active(ctx)
	if err != nil || active != old {
		t.Fatal(active, err)
	}
	gen, err := db.BeginGeneration(ctx, store.Manifest(fingerprint(cfg)))
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Blob(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	hit := store.Hit{ID: store.Hash("chunk"), Hash: store.Hash("source"), Content: "package a", Start: 1, End: 1}
	vs := [][]float32{{1, 0}}
	v := &store.VectorBatch{Path: vector.Pack(names, vs)}
	if err = db.AddVectors(ctx, v, 1, vector.Pack([]string{hit.ID}, vs)); err != nil {
		t.Fatal(err)
	}
	if err = db.CommitChunks(ctx, gen.ID, b, []store.Hit{hit}, v, true, false); err != nil {
		t.Fatal(err)
	}
	if err = inventory(ctx, db, gen.ID, fingerprint(cfg), beforeActivation); err != nil {
		t.Fatal(err)
	}
	if err = db.Activate(ctx, gen, true); err != nil {
		t.Fatal(err)
	}
	if err = Check(ctx, db, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.Exec("UPDATE chunk_vectors SET data=?", v.Path); err != nil {
		t.Fatal(err)
	}
	if err = Check(ctx, db, cfg); err == nil {
		t.Fatal("accepted another ID with the same byte length")
	}
	if _, err = db.Write.Exec("DELETE FROM path_vectors"); err != nil {
		t.Fatal(err)
	}
	if err = inventory(ctx, db, gen.ID, fingerprint(cfg), onStartup); err == nil {
		t.Fatal("missing path accepted")
	}
}
