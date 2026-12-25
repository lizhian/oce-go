package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/lizhian/oce-go/internal/config"
)

var (
	ErrConflict   = errors.New("该 kind + model 下已存在相同 api_key 的凭据")
	ErrCredential = errors.New("invalid model credential")
)

type Credential struct {
	ID                int64    `json:"id"`
	Kind              string   `json:"kind"`
	Provider          *string  `json:"provider"`
	Name              string   `json:"name"`
	Status            string   `json:"status"`
	Priority          int      `json:"priority"`
	Endpoint          *string  `json:"endpoint"`
	Model             *string  `json:"model"`
	Timeout           int      `json:"timeout_seconds"`
	RateLimit         *int     `json:"rate_limit"`
	Note              *string  `json:"note"`
	Dimensions        *int     `json:"dimensions"`
	MaxBatchSize      *int     `json:"max_batch_size"`
	MaxBatchChars     *int     `json:"max_batch_chars"`
	MaxInputChars     *int     `json:"max_input_chars"`
	InputOverlapChars *int     `json:"input_overlap_chars"`
	TopN              *int     `json:"top_n"`
	MinScore          *float64 `json:"min_score"`
	TPMLimit          *int     `json:"tpm_limit"`
	MaxCandidates     *int     `json:"max_candidates"`
	OutputTopK        *int     `json:"output_top_k"`
	SnippetChars      *int     `json:"snippet_chars"`
	NumRewrites       *int     `json:"num_rewrites"`
	Last4             string   `json:"api_key_last4"`
	LastUsed          *string  `json:"last_used_at"`
	Created           string   `json:"created_at"`
	Updated           string   `json:"updated_at"`
	APIKey            string   `json:"-"`
}

// Keep plaintext out of all public encoders, including accidental serialization
// of an unfiltered credential. The private envelope is only used by SQLite.
type saved struct {
	Credential
	Key string `json:"api_key"`
}

func decodeCredential(row interface{ Scan(...any) error }) (Credential, error) {
	var data, created, updated string
	var id int64
	if err := row.Scan(&id, &data, &created, &updated); err != nil {
		return Credential{}, err
	}
	var db saved
	if err := json.Unmarshal([]byte(data), &db); err != nil {
		return Credential{}, err
	}
	c := db.Credential
	c.ID = id
	c.Created = created
	c.Updated = updated
	c.APIKey = db.Key
	key := []rune(c.APIKey)
	c.Last4 = string(key[max(0, len(key)-4):])
	return c, nil
}
func (d *DB) Credentials(ctx context.Context) ([]Credential, error) {
	rows, err := d.Read.QueryContext(ctx, `SELECT id,config,created_at,updated_at FROM model_credentials ORDER BY kind,json_extract(config,'$.priority'),id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Credential{}
	for rows.Next() {
		c, err := decodeCredential(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (c Credential) validate() error {
	if c.Name == "" || c.APIKey == "" || !slices.Contains([]string{"embed", "rerank", "llm_rerank", "query_rewrite", "intent"}, c.Kind) || (c.Status != "active" && c.Status != "disabled") || c.Timeout <= 0 || c.Timeout > 86400 {
		return ErrCredential
	}
	if c.Endpoint != nil && *c.Endpoint != "" && !config.ValidURL(*c.Endpoint) {
		return ErrCredential
	}
	for _, v := range []*int{c.MaxBatchSize, c.MaxBatchChars, c.MaxInputChars, c.Dimensions, c.TopN, c.OutputTopK, c.MaxCandidates, c.SnippetChars, c.NumRewrites} {
		if v != nil && *v <= 0 {
			return ErrCredential
		}
	}
	if c.InputOverlapChars != nil && *c.InputOverlapChars < 0 || c.MinScore != nil && (*c.MinScore < 0 || *c.MinScore > 1) {
		return ErrCredential
	}
	return nil
}

// SaveCredential overlays non-null inputs on a source row for patch/duplicate.
func (d *DB) SaveCredential(ctx context.Context, id int64, duplicate bool, patch map[string]json.RawMessage) (Credential, error) {
	var out Credential
	err := d.Tx(ctx, func(tx *sql.Tx) error {
		base := Credential{Priority: 100, Status: "active", Timeout: 30}
		if id != 0 {
			var err error
			base, err = decodeCredential(tx.QueryRowContext(ctx, "SELECT id,config,created_at,updated_at FROM model_credentials WHERE id=?", id))
			if err != nil {
				return err
			}
		}
		for k, v := range patch {
			if string(v) == "null" || slices.Contains([]string{"id", "created_at", "updated_at", "api_key_last4", "last_used_at"}, k) {
				delete(patch, k)
			}
		}
		value := saved{base, base.APIKey}
		raw, err := json.Marshal(patch)
		if err != nil {
			return err
		}
		if json.Unmarshal(raw, &value) != nil {
			return ErrCredential
		}
		c := value.Credential
		c.APIKey = value.Key
		if err = c.validate(); err != nil {
			return err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		var row *sql.Row
		if id == 0 || duplicate {
			row = tx.QueryRowContext(ctx, `INSERT INTO model_credentials(kind,model,key_hash,config,created_at,updated_at)
 VALUES(?,?,?,?,?,?) RETURNING id,config,created_at,updated_at`, c.Kind, c.Model, Hash(c.APIKey), string(data), now, now)
		} else {
			row = tx.QueryRowContext(ctx, `UPDATE model_credentials SET kind=?,model=?,key_hash=?,config=?,updated_at=? WHERE id=?
 RETURNING id,config,created_at,updated_at`, c.Kind, c.Model, Hash(c.APIKey), string(data), now, id)
		}
		out, err = decodeCredential(row)
		if err != nil && strings.Contains(err.Error(), "UNIQUE constraint") {
			return ErrConflict
		}
		return err
	})
	return out, err
}

func (d *DB) DeleteCredential(ctx context.Context, id int64) error {
	res, err := d.Write.ExecContext(ctx, "DELETE FROM model_credentials WHERE id=?", id)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err == nil && count == 0 {
		return sql.ErrNoRows
	}
	return err
}
