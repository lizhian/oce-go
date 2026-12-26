package store

import "testing"

// One occurrence with the little-endian float32 unit vector [1].
func unitBatch(id string) *VectorBatch {
	data := append([]byte(id), 0, 0, 128, 63)
	return &VectorBatch{count: 1, bytes: len(data), blocks: []block{{1, data}}}
}

func TestStagedBlocksRollbackPublishAndCleanup(t *testing.T) {
	ctx := t.Context()
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	g, err := db.BeginGeneration(ctx, "{}")
	if err != nil {
		t.Fatal(err)
	}
	_, ids, err := db.Ingest(ctx, []Upload{{"big.go", "package x"}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Blob(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	v := &VectorBatch{}
	var hits []Hit
	for i := range 9 {
		id := Hash(string(rune('A' + i)))
		hits = append(hits, Hit{ID: id, Content: id, Hash: Hash(id), Start: i + 1, End: i + 1})
		if err = db.AddVectors(ctx, v, 1, make([]byte, 1<<20)); err != nil {
			t.Fatal(err)
		}
	}
	if len(v.blocks) != 8 || v.token == "" {
		t.Fatal("spill limit not applied")
	}
	count := func(want, staged int) {
		t.Helper()
		var total, temp int
		err := db.Read.QueryRow("SELECT (SELECT count(*) FROM chunk_vectors),(SELECT count(*) FROM vector_staging)").Scan(&total, &temp)
		if err != nil || total != want || temp != staged {
			t.Fatal(total, temp, err)
		}
	}
	count(0, 1)
	if _, err = db.Write.Exec("CREATE TRIGGER abort_ready BEFORE UPDATE OF status ON blobs BEGIN SELECT raise(ABORT,'rollback'); END"); err != nil {
		t.Fatal(err)
	}
	if err = db.CommitChunks(ctx, g.ID, b, hits, v, false, true); err == nil {
		t.Fatal("expected rollback")
	}
	count(0, 1)
	if _, err = db.Write.Exec("DROP TRIGGER abort_ready"); err != nil {
		t.Fatal(err)
	}
	if err = db.CommitChunks(ctx, g.ID, b, hits, v, false, true); err != nil {
		t.Fatal(err)
	}
	count(9, 0)
	if _, err = db.Write.Exec("INSERT INTO vector_staging VALUES('orphan',0,1,x'00')"); err != nil {
		t.Fatal(err)
	}
	if err = db.InterruptBuilds(ctx); err != nil {
		t.Fatal(err)
	}
	count(9, 0)
	if _, err = db.Write.Exec("DELETE FROM blobs"); err != nil {
		t.Fatal(err)
	}
	count(0, 0)
}

func TestVectorMigrationPreservesOtherSettings(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Write.Exec(`DROP TABLE chunk_vectors; DROP TABLE path_vectors; DROP TABLE vector_staging;
 DELETE FROM _migrations WHERE file='1798156807_vectors.go';
 INSERT INTO setting_overrides VALUES('ZVEC_HNSW_EF_SEARCH','100'),('RETRIEVAL_DEFAULT_TOP_K','25')`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	var key, value string
	if err = db.Read.QueryRow("SELECT count(*),key,value FROM setting_overrides").Scan(&n, &key, &value); err != nil || n != 1 || key != "RETRIEVAL_DEFAULT_TOP_K" || value != "25" {
		t.Fatal(n, key, value, err)
	}
	if _, _, err = db.VectorCounts(t.Context(), "new"); err != nil {
		t.Fatal(err)
	}
}
