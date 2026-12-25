package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestBootstrapAndRollback(t *testing.T) {
	dir := t.TempDir()
	for n := 0; n < 2; n++ {
		d, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		if err = d.Read.QueryRow("SELECT count(*) FROM chains").Scan(&count); err != nil || count != n {
			t.Fatal(count, err)
		}
		err = d.Tx(context.Background(), func(tx *sql.Tx) error {
			if _, err := tx.Exec("INSERT INTO chains VALUES('discard',1,0)"); err != nil {
				return err
			}
			return context.Canceled
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err = d.Write.Exec("INSERT INTO chains VALUES(?,1,0)", n); err != nil {
			t.Fatal(err)
		}
		if err = d.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
