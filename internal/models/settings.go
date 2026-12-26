package models

import "github.com/lizhian/oce-go/internal/config"

// Use the selected keys (including rerank fallback) to report whether a
// secret is configured. PanelSettings masks them before serialization.
func (m *Client) PanelSettings(saved config.Overrides) []config.Setting {
	c := m.Cfg
	c.Embed.APIKey, c.Rerank.APIKey, c.LLM.APIKey = m.embed.key, m.rerank.key, m.rank.key
	if m.typeSafe {
		c.Search.IntentProviderAPIKey = m.intent.key
	}
	return c.PanelSettings(saved, m.CredentialSettings())
}

// CredentialSettings uses presence, not a comparison with the defaults:
// a credential may explicitly specify the same value as the environment.
func (m *Client) CredentialSettings() map[string]any {
	values := map[string]any{}
	e, r, l := m.active["embed"], m.active["rerank"], m.active["llm_rerank"]
	q, i := m.active["query_rewrite"], m.active["intent"]
	if e.ID != 0 {
		values["EMBED_MODEL"] = m.embed.model
		values["EMBED_ENDPOINT"] = m.embed.url
		values["EMBED_TIMEOUT_SECONDS"] = e.Timeout
	}
	override(values, "EMBED_DIMENSIONS", e.Dimensions)
	override(values, "EMBED_MAX_BATCH_SIZE", e.MaxBatchSize)
	override(values, "EMBED_MAX_BATCH_CHARS", e.MaxBatchChars)
	override(values, "EMBED_MAX_INPUT_CHARS", e.MaxInputChars)
	override(values, "EMBED_INPUT_OVERLAP_CHARS", e.InputOverlapChars)
	if r.ID != 0 {
		values["RERANK_MODEL"] = m.rerank.model
		values["RERANK_ENDPOINT"] = m.rerank.url
		values["RERANK_TIMEOUT_SECONDS"] = r.Timeout
	}
	override(values, "RERANK_TOP_N", r.TopN)
	override(values, "RERANK_MIN_SCORE", r.MinScore)
	override(values, "LLM_MODEL", l.Model)
	override(values, "LLM_BASE_URL", l.Endpoint)
	override(values, "LLM_MAX_CANDIDATES", l.MaxCandidates)
	override(values, "LLM_SNIPPET_CHARS", l.SnippetChars)
	override(values, "LLM_OUTPUT_TOP_K", l.OutputTopK)
	override(values, "LLM_TPM_LIMIT", l.TPMLimit)
	override(values, "RETRIEVAL_QUERY_REWRITE_MODEL", q.Model)
	override(values, "RETRIEVAL_QUERY_REWRITE_NUM", q.NumRewrites)
	override(values, "RETRIEVAL_INTENT_PROVIDER_MODEL", i.Model)
	override(values, "RETRIEVAL_INTENT_PROVIDER_BASE_URL", i.Endpoint)
	return values
}

func override[T any](values map[string]any, key string, value *T) {
	if value != nil {
		values[key] = *value
	}
}
