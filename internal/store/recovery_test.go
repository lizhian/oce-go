package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
)

func TestUpgradeAndInstanceID(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	readID := func(db *DB) string {
		t.Helper()
		var id string
		if err := db.Read.QueryRow("SELECT queue_id FROM instance").Scan(&id); err != nil || len(id) != 32 {
			t.Fatal(id, err)
		}
		return id
	}
	id := readID(d)
	// Restore the schema as it existed before the endpoint index was added.
	_, err = d.Write.Exec("ALTER TABLE symbol_occurrences DROP COLUMN endpoint; DELETE FROM _migrations WHERE file='1798156802_symbol_endpoint.go'")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err = d.Read.Exec("SELECT endpoint FROM symbol_occurrences"); err != nil {
		t.Fatal(err)
	}
	other, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if id != readID(d) || id == readID(other) {
		t.Fatal("queue ID is not stable and unique")
	}
}

func TestSQLiteFullRollsBackWholeUpload(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	// Limit only this test database. Exercise SQLITE_FULL without exhausting
	// the host volume or mocking SQLite's commit/rollback behavior.
	var pages int
	if err = d.Write.QueryRow("PRAGMA max_page_count=1").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 512<<10)
	rand.Read(body)
	batch := []Upload{{"first.txt", "one"}, {"second.txt", base64.RawStdEncoding.EncodeToString(body)}}
	const sqliteFull = 13
	var dbErr interface{ Code() int }
	if _, _, err = d.Ingest(ctx, batch); !errors.As(err, &dbErr) || dbErr.Code() != sqliteFull {
		t.Fatal("expected SQLITE_FULL", err)
	}
	for _, table := range []string{"blobs", "sources"} {
		var count int
		if err = d.Read.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatal(table, count, err)
		}
	}
	if _, err = d.Write.Exec("PRAGMA max_page_count=10000"); err != nil {
		t.Fatal(err)
	}
	if _, ids, err := d.Ingest(ctx, batch); err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
}

func TestMismatchedSourceReference(t *testing.T) {
	ctx := t.Context()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, ids, err := d.Ingest(ctx, []Upload{{"a.txt", "alpha"}, {"b.txt", "bravo"}})
	if err != nil {
		t.Fatal(err)
	}
	// A valid, decompressible source from a different blob is still corrupt.
	if _, err = d.Write.Exec("UPDATE blobs SET source=? WHERE id=?", Hash("bravo"), ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Source(ctx, ids[0]); err == nil {
		t.Fatal("accepted another blob's source")
	}
}
