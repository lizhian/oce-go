package store

import (
	"context"
	"testing"

	"github.com/lizhian/oce-go/internal/chunking"
)

func TestChunkScopeAndGeneration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	names, ids, err := d.Ingest(ctx, []Upload{{"a.py", "def handler(): pass"}, {"b.py", "def handler(): pass"}})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := d.BeginGeneration(ctx, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Activate(ctx, gen, false); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for i, id := range ids {
		b, err := d.Blob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		hits := Locate(b, []chunking.Chunk{{Start: 1, End: 1, Content: "def handler(): pass"}})
		keys = append(keys, hits[0].ID)
		if err = d.CommitChunks(ctx, gen.ID, b, hits, unitBatch(hits[0].ID), false, false); err != nil {
			t.Fatal(err)
		}
		got, err := d.Exact(ctx, gen.ID, ids[i:i+1], []string{"handler"}, 20)
		if err != nil || len(got) != 1 || got[0].Name != names[i] || got[0].Score != .95 {
			t.Fatal(got, err)
		}
	}
	hits, err := d.Hits(ctx, gen.ID, keys)
	if err != nil || len(hits) != 2 || hits[0].Hash != hits[1].Hash || hits[0].ID == hits[1].ID {
		t.Fatal(hits, err)
	}
	hits, err = d.FirstByPath(ctx, gen.ID, names)
	if err != nil || len(hits) != 2 {
		t.Fatal(hits, err)
	}
	if err = d.Activate(ctx, Generation{ID: "bogus"}, true); err == nil {
		t.Fatal("activated nonexisting generation")
	}
	active, err := d.Active(ctx)
	if err != nil || active.ID != gen.ID {
		t.Fatal(active, err)
	}
}

func TestRepeatedASTSpan(t *testing.T) {
	b := Blob{ID: 13, Name: Hash("src/icons/index.ts"), Path: "src/icons/index.ts"}
	same := chunking.Chunk{Start: 75, End: 75, Content: "export const icon = 'large path'"}
	other := same
	other.Start = 76
	other.End = 76
	hits := Locate(b, []chunking.Chunk{same, same, other})
	if len(hits) != 2 || hits[0].ID == hits[1].ID {
		t.Fatalf("expected 2 distinct occurrences, got %d", len(hits))
	}
}
