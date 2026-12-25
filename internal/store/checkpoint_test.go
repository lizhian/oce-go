package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestSync(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	a, b := Upload{"路径/f.go", "package f\r\n"}, Upload{"b.go", "package f\r\n"}
	names, ids, err := d.Ingest(ctx, []Upload{a, b, a})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 3 || ids[0] != ids[2] || names[0] == names[1] {
		t.Fatal(names, ids)
	}
	body, err := d.Source(ctx, ids[0])
	if err != nil || body != a.Content {
		t.Fatal(body, err)
	}
	u, p, err := d.Missing(ctx, append(names, "missing"))
	if err != nil || !slices.Equal(u, []string{"missing"}) || !slices.Equal(p, names) {
		t.Fatal(u, p, err)
	}
	d.Write.Exec("UPDATE blobs SET status='ready'")
	token, err := d.Checkpoint(ctx, Scope{Added: names, Deleted: names[1:2]})
	if err != nil || len(token) != 34 || !strings.HasSuffix(token, ":1") {
		t.Fatal(token, err)
	}
	check := func(s Scope, want []int64) {
		t.Helper()
		got, e := d.Resolve(ctx, s)
		if e != nil || !slices.Equal(got, want) {
			t.Fatal(got, want, e)
		}
	}
	check(Scope{Checkpoint: token}, ids[:1])
	check(Scope{Checkpoint: token, Added: names, Deleted: names}, nil)
	check(Scope{Checkpoint: token}, ids[:1])
	next, err := d.Checkpoint(ctx, Scope{Checkpoint: token, Added: names[1:2], Deleted: names[1:2]})
	if err != nil || !strings.HasSuffix(next, ":2") {
		t.Fatal(next, err)
	}
	check(Scope{Checkpoint: token}, ids[:2])
	for tok, want := range map[string]error{"": ErrScope, "bad": ErrToken, strings.Repeat("a", 32) + ":2": ErrMissingChain} {
		if _, err = d.Resolve(ctx, Scope{Checkpoint: tok}); !errors.Is(err, want) {
			t.Fatal(tok, err)
		}
	}
	if _, err = d.Write.Exec("UPDATE sources SET body=x'0000'"); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Source(ctx, ids[0]); err == nil {
		t.Fatal("accepted corrupted source")
	}
}
