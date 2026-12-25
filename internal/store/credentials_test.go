package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestCredentialLifecycle(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	save := func(id int64, dup bool, in string) (Credential, error) {
		var patch map[string]json.RawMessage
		if err := json.Unmarshal([]byte(in), &patch); err != nil {
			t.Fatal(err)
		}
		return d.SaveCredential(ctx, id, dup, patch)
	}
	a, err := save(0, false, `{"api_key":"secret4321","kind":"embed","name":"first","model":"model","priority":2}`)
	if err != nil || a.Last4 != "4321" {
		t.Fatal(err)
	}
	if _, err = save(a.ID, true, "{}"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	b, err := save(a.ID, true, `{"kind":"rerank","name":"copy"}`)
	if err != nil || b.APIKey != a.APIKey || b.ID == a.ID {
		t.Fatal(err)
	}
	if _, err = save(a.ID, false, `{"priority":4,"api_key":"redacted1234"}`); err != nil {
		t.Fatal(err)
	}
	creds, err := d.Credentials(ctx)
	if err != nil || len(creds) != 2 || creds[0].Priority != 4 || creds[0].Last4 != "1234" {
		t.Fatal(err)
	}
	enc, _ := json.Marshal(creds)
	if strings.Contains(string(enc), "secret") || strings.Contains(string(enc), "redacted") {
		t.Fatal("leak")
	}
	if err = d.DeleteCredential(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
}
