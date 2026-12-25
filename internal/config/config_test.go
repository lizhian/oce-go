package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PORT", "9000")
	cfg, err := Read(dir, "")
	if err != nil || cfg.Port != 9000 || cfg.APIKey == "" || cfg.APIKey != cfg.AdminKey {
		t.Fatal(err)
	}
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "override")
	os.WriteFile(path, []byte("PORT=9999\nADMIN_API_KEY=private\nRETRIEVAL_INTENT_PROVIDER_API_KEY=secret\n"), 0600)
	c, err := Read(dir, path)
	if err != nil || c.APIKey != cfg.APIKey || c.Port != 9999 || c.AdminKey != "private" {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(c.Effective())
	if strings.Contains(string(encoded), "secret") {
		t.Fatal("secret in bench response")
	}
	patch := Hot{"retrieval": {"default_top_k": "31"}, "flags": {"llm_rerank_enabled": "true"}, "milvus": {"hnsw_ef_search": "100"}}
	next, err := c.Patched(patch, true)
	if err != nil || next.Search.DefaultTopK != 31 || !next.LLM.RerankEnabled || c.LLM.RerankEnabled || next.Vector.HNSWEFSearch != 100 {
		t.Fatal(err)
	}
	for _, k := range []string{"intent_provider_api_key", "default_top_k", "unknown"} {
		if _, err := next.Patched(Hot{"retrieval": {k: 999}}, true); err == nil {
			t.Fatal(k)
		}
	}
}
