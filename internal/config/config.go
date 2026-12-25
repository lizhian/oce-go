package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Dir        string
	Host       string `env:"HOST" default:"127.0.0.1"`
	Port       int    `env:"PORT" default:"8986" ge:"1" le:"65535"`
	APIKey     string `env:"API_KEY" json:"-"`
	AdminKey   string `env:"ADMIN_API_KEY" json:"-"`
	Origins    string `env:"CORS_ORIGINS"`
	RedisURL   string `env:"REDIS_URL" json:"-"`
	QueueName  string `env:"REDIS_QUEUE_NAME" default:"oce-go:embed_queue"`
	HotConfig  string `env:"OCE_BENCH_HOT_CONFIG"`
	Embed      Embedding
	Rerank     Rerank
	LLM        LLM
	Chunk      Chunking
	Search     Retrieval
	Vector     Zvec
	Worker     Worker
	Monitoring Monitoring
	Log        Log
}

func Init(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file := filepath.Join(dir, ".env")
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	key := make([]byte, 32)
	rand.Read(key)
	_, err = fmt.Fprintf(f, "# oce-go service configuration\nAPI_KEY=sk-%s\nADMIN_API_KEY=\nHOST=127.0.0.1\nPORT=8986\nCORS_ORIGINS=\nREDIS_URL=\nEMBED_ENDPOINT=http://127.0.0.1:8994/v1/embeddings\nEMBED_MODEL=f2llm-v2-0.6b\nEMBED_DIMENSIONS=1024\nRERANK_ENABLED=true\n", hex.EncodeToString(key))
	return errors.Join(err, f.Close())
}

// Read does not modify the process environment. A credential loaded from the
// database can override model settings later without changing these defaults.
func Read(dir, override string) (Config, error) {
	vars, err := godotenv.Read(filepath.Join(dir, ".env"))
	if err != nil {
		return Config{}, err
	}
	for _, s := range os.Environ() {
		k, v, _ := strings.Cut(s, "=")
		vars[k] = v
	}
	if override != "" {
		extra, err := godotenv.Read(override)
		if err != nil {
			return Config{}, err
		}
		for k, v := range extra {
			vars[k] = v
		}
	}
	c := Config{Dir: dir}
	if err = populate(reflect.ValueOf(&c).Elem(), vars); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(c.APIKey) == "" {
		return Config{}, errors.New("API_KEY must be set")
	}
	if c.AdminKey == "" {
		c.AdminKey = c.APIKey
	}
	if c.Chunk.RecursiveOverlap >= c.Chunk.RecursiveSize {
		return Config{}, errors.New("CHUNK_RECURSIVE_OVERLAP must be smaller than CHUNK_RECURSIVE_SIZE")
	}
	if c.Embed.InputOverlapChars >= c.Embed.MaxInputChars {
		return Config{}, errors.New("EMBED_INPUT_OVERLAP_CHARS must be smaller than EMBED_MAX_INPUT_CHARS")
	}
	if c.Embed.Dimensions > 65536 {
		return Config{}, errors.New("EMBED_DIMENSIONS exceeds 65536")
	}
	for name, v := range map[string]string{"EMBED_ENDPOINT": c.Embed.Endpoint, "RERANK_ENDPOINT": c.Rerank.Endpoint, "LLM_BASE_URL": c.LLM.BaseURL, "RETRIEVAL_INTENT_PROVIDER_BASE_URL": c.Search.IntentProviderBaseURL} {
		if v != "" && !ValidURL(v) {
			return Config{}, fmt.Errorf("invalid %s", name)
		}
	}
	return c, nil
}
func ValidURL(str string) bool {
	u, err := url.Parse(str)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}
func populate(v reflect.Value, vars map[string]string) error {
	for n := 0; n < v.NumField(); n++ {
		f := v.Field(n)
		tag := v.Type().Field(n).Tag
		if f.Kind() == reflect.Struct {
			if err := populate(f, vars); err != nil {
				return err
			}
			continue
		}
		k := tag.Get("env")
		if k == "" {
			continue
		}
		raw, ok := vars[k]
		if !ok {
			raw = tag.Get("default")
		}
		if err := set(f, tag, raw); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

func set(f reflect.Value, t reflect.StructTag, raw string) error {
	var x float64
	switch f.Kind() {
	case reflect.String:
		f.SetString(raw)
		return nil
	case reflect.Bool:
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "1", "t", "yes", "on", "true":
			f.SetBool(true)
		case "0", "f", "no", "off", "false":
			f.SetBool(false)
		default:
			return errors.New("expected boolean")
		}
		return nil
	case reflect.Int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return errors.New("expected integer")
		}
		f.SetInt(int64(n))
		x = float64(n)
	case reflect.Float64:
		var err error
		x, err = strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return errors.New("expected finite number")
		}
		f.SetFloat(x)
	}
	for _, op := range []string{"ge", "le", "gt", "lt"} {
		s := t.Get(op)
		if s == "" {
			continue
		}
		b, _ := strconv.ParseFloat(s, 64)
		if (op == "ge" && x < b) || (op == "le" && x > b) || (op == "gt" && x <= b) || (op == "lt" && x >= b) {
			return fmt.Errorf("value must satisfy %s %s", op, s)
		}
	}
	return nil
}

type Hot map[string]map[string]any

// Only writable, non-secret fields appear in the benchmark API.
func (c *Config) hotFields() map[string]map[string]reflect.Value {
	out := map[string]map[string]reflect.Value{}
	for group, p := range map[string]any{"retrieval": &c.Search, "milvus": &c.Vector, "rerank": &c.Rerank, "flags": &c.LLM} {
		out[group] = map[string]reflect.Value{}
		v := reflect.ValueOf(p).Elem()
		for j := 0; j < v.NumField(); j++ {
			name := v.Type().Field(j).Tag.Get("json")
			if name == "-" || (group == "milvus" && name != "hnsw_ef_search") || (group == "rerank" && name != "top_n" && name != "min_score") || group == "flags" {
				continue
			}
			out[group][name] = v.Field(j)
		}
	}
	out["flags"]["rerank_enabled"] = reflect.ValueOf(&c.Rerank.Enabled).Elem()
	out["flags"]["llm_rerank_enabled"] = reflect.ValueOf(&c.LLM.RerankEnabled).Elem()
	return out
}

func (c Config) Effective() Hot {
	snap := Hot{}
	for group, fields := range c.hotFields() {
		snap[group] = map[string]any{}
		for k, v := range fields {
			snap[group][k] = v.Interface()
		}
	}
	return snap
}

type PatchError struct {
	Code, Message string
	Details       map[string]any
}

func (e *PatchError) Error() string { return e.Message }

func (c Config) Patched(patch Hot, pathsBuilt bool) (Config, error) {
	groups := c.hotFields()
	for group, values := range patch {
		fields, ok := groups[group]
		if !ok {
			continue
		}
		for k, raw := range values {
			v, ok := fields[k]
			if !ok {
				return c, &PatchError{"HOT_CONFIG_UNKNOWN_FIELD", "unknown " + group + " field(s): " + k, map[string]any{"group": group, "unknown": []string{k}}}
			}
			var tag reflect.StructTag
			for _, typ := range []any{c.Search, c.Vector, c.Rerank} {
				t := reflect.TypeOf(typ)
				for j := 0; j < t.NumField(); j++ {
					if t.Field(j).Tag.Get("json") == k {
						tag = t.Field(j).Tag
					}
				}
			}
			if raw == nil {
				return c, &PatchError{"HOT_CONFIG_INVALID", "invalid " + k, nil}
			}
			if err := set(v, tag, fmt.Sprint(raw)); err != nil {
				return c, &PatchError{"HOT_CONFIG_INVALID", fmt.Sprintf("%s: %v", k, err), nil}
			}
		}
	}
	if c.Search.PathIndexEnabled && !pathsBuilt {
		return c, &PatchError{"HOT_CONFIG_UNSUPPORTED", "cannot enable path_index_enabled at runtime", map[string]any{"field": "path_index_enabled"}}
	}
	return c, nil
}
