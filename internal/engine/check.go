package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
)

func Check(ctx context.Context, db *store.DB, c config.Config) error {
	gen, err := db.Active(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		fmt.Println("No index yet")
		return nil
	}
	if err != nil {
		return err
	}
	p := fingerprint(c)
	if gen.Config != store.Manifest(p) {
		return ErrReindex
	}
	pair, err := vector.Open(filepath.Join(c.Dir, "vectors"), gen.ID, p.vectorConfig(), false)
	if err != nil {
		return err
	}
	defer pair.Close()
	var expected int
	if err = db.Read.QueryRowContext(ctx, "SELECT count(*) FROM blob_chunks WHERE gen=?", gen.ID).Scan(&expected); err != nil {
		return err
	}
	got, err := pair.Chunks.Count()
	if err != nil {
		return err
	}
	if int(got) != expected {
		return fmt.Errorf("expected %d chunk vectors, got %d; run reindex", expected, got)
	}
	fmt.Printf("Active index OK (%d chunk vectors)\n", got)
	return nil
}
