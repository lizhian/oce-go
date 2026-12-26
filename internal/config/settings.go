// Settings mirror the upstream OCE 0.3.1 field names and limits.
package config

type Embedding struct {
	Enabled           bool    `json:"enabled" env:"EMBED_ENABLED" default:"true" apply:"live"`
	Endpoint          string  `json:"endpoint" env:"EMBED_ENDPOINT" default:"http://127.0.0.1:8994/v1/embeddings" apply:"reindex"`
	APIKey            string  `json:"-" env:"EMBED_API_KEY" default:"sk-oce-llama-server"`
	Model             string  `json:"model" env:"EMBED_MODEL" default:"f2llm-v2-0.6b" apply:"reindex"`
	Dimensions        int     `json:"dimensions" env:"EMBED_DIMENSIONS" default:"1024" ge:"1" le:"65536" apply:"reindex"`
	MaxBatchSize      int     `json:"max_batch_size" env:"EMBED_MAX_BATCH_SIZE" default:"32" ge:"1" le:"256" apply:"live"`
	MaxBatchChars     int     `json:"max_batch_chars" env:"EMBED_MAX_BATCH_CHARS" default:"32000" ge:"1" apply:"live"`
	MaxInputChars     int     `json:"max_input_chars" env:"EMBED_MAX_INPUT_CHARS" default:"8000" ge:"1" apply:"reindex"`
	InputOverlapChars int     `json:"input_overlap_chars" env:"EMBED_INPUT_OVERLAP_CHARS" default:"400" ge:"0" apply:"reindex"`
	MaxConcurrency    int     `json:"max_concurrency" env:"EMBED_MAX_CONCURRENCY" default:"4" ge:"1" le:"32"`
	TimeoutSeconds    float64 `json:"timeout_seconds" env:"EMBED_TIMEOUT_SECONDS" default:"60.0" gt:"0" apply:"live"`
	Proxy             string  `json:"proxy" env:"EMBED_PROXY" default:""`
	QueryInstruction  string  `json:"query_instruction" env:"EMBED_QUERY_INSTRUCTION" default:"" apply:"reindex"`
}
type Rerank struct {
	Enabled        bool    `json:"enabled" env:"RERANK_ENABLED" default:"true" apply:"live"`
	Endpoint       string  `json:"endpoint" env:"RERANK_ENDPOINT" default:"http://127.0.0.1:8994/v1/rerank"`
	APIKey         string  `json:"-" env:"RERANK_API_KEY" default:""`
	Model          string  `json:"model" env:"RERANK_MODEL" default:"jina-reranker-v3.5" apply:"live"`
	TopN           int     `json:"top_n" env:"RERANK_TOP_N" default:"10" ge:"1" le:"100" apply:"live"`
	MinScore       float64 `json:"min_score" env:"RERANK_MIN_SCORE" default:"0.05" ge:"0.0" le:"1.0" apply:"live"`
	TimeoutSeconds float64 `json:"timeout_seconds" env:"RERANK_TIMEOUT_SECONDS" default:"60.0" gt:"0" apply:"live"`
}
type LLM struct {
	RerankEnabled bool   `json:"rerank_enabled" env:"LLM_RERANK_ENABLED" default:"false" apply:"live"`
	Model         string `json:"model" env:"LLM_MODEL" default:"Qwen/Qwen2.5-7B-Instruct" apply:"live"`
	APIKey        string `json:"-" env:"LLM_API_KEY" default:""`
	BaseURL       string `json:"base_url" env:"LLM_BASE_URL" default:"https://api.siliconflow.cn/v1"`
	Proxy         string `json:"proxy" env:"LLM_PROXY" default:""`
	MaxCandidates int    `json:"max_candidates" env:"LLM_MAX_CANDIDATES" default:"50" ge:"10" le:"100" apply:"live"`
	OutputTopK    int    `json:"output_top_k" env:"LLM_OUTPUT_TOP_K" default:"10" ge:"1" le:"50" apply:"live"`
	SnippetChars  int    `json:"snippet_chars" env:"LLM_SNIPPET_CHARS" default:"1600" ge:"200" le:"4000" apply:"live"`
	TPMLimit      int    `json:"tpm_limit" env:"LLM_TPM_LIMIT" default:"0" ge:"0" apply:"live"`
}
type Chunking struct {
	RecursiveSize    int `json:"recursive_size" env:"CHUNK_RECURSIVE_SIZE" default:"6000" ge:"1" apply:"reindex"`
	RecursiveOverlap int `json:"recursive_overlap" env:"CHUNK_RECURSIVE_OVERLAP" default:"200" ge:"0" apply:"reindex"`
	ASTMaxSize       int `json:"ast_max_size" env:"CHUNK_AST_MAX_SIZE" default:"1500" ge:"1" apply:"reindex"`
	ASTOverlap       int `json:"ast_overlap" env:"CHUNK_AST_OVERLAP" default:"0" ge:"0" apply:"reindex"`
}
type Retrieval struct {
	DefaultTopK                  int     `json:"default_top_k" env:"RETRIEVAL_DEFAULT_TOP_K" default:"30" ge:"1" le:"200" apply:"live"`
	VectorThreshold              float64 `json:"vector_threshold" env:"RETRIEVAL_VECTOR_THRESHOLD" default:"0.0" ge:"0.0" le:"1.0" apply:"live"`
	FinalSelectK                 int     `json:"final_select_k" env:"RETRIEVAL_FINAL_SELECT_K" default:"10" ge:"1" le:"50" apply:"live"`
	RRFK                         int     `json:"rrf_k" env:"RETRIEVAL_RRF_K" default:"60" ge:"1" apply:"live"`
	ConfidenceFloor              float64 `json:"confidence_floor" env:"RETRIEVAL_CONFIDENCE_FLOOR" default:"0.0" ge:"0.0" le:"1.0" apply:"live"`
	ExactMaxScopeBlobs           int     `json:"exact_max_scope_blobs" env:"RETRIEVAL_EXACT_MAX_SCOPE_BLOBS" default:"2000" ge:"0" apply:"live"`
	ExactTimeoutSeconds          float64 `json:"exact_timeout_seconds" env:"RETRIEVAL_EXACT_TIMEOUT_SECONDS" default:"2.0" gt:"0.0" apply:"live"`
	QueryDecompositionEnabled    bool    `json:"query_decomposition_enabled" env:"RETRIEVAL_QUERY_DECOMPOSITION_ENABLED" default:"true" apply:"live"`
	QueryMaxQueries              int     `json:"query_max_queries" env:"RETRIEVAL_QUERY_MAX_QUERIES" default:"4" ge:"1" le:"8" apply:"live"`
	QueryMinFacetChars           int     `json:"query_min_facet_chars" env:"RETRIEVAL_QUERY_MIN_FACET_CHARS" default:"8" ge:"1" apply:"live"`
	QueryFacetWeight             float64 `json:"query_facet_weight" env:"RETRIEVAL_QUERY_FACET_WEIGHT" default:"0.75" gt:"0.0" le:"1.0" apply:"live"`
	PerQueryTopK                 int     `json:"per_query_top_k" env:"RETRIEVAL_PER_QUERY_TOP_K" default:"20" ge:"1" le:"100" apply:"live"`
	MaxChunksPerPath             int     `json:"max_chunks_per_path" env:"RETRIEVAL_MAX_CHUNKS_PER_PATH" default:"2" ge:"1" le:"20" apply:"live"`
	MaxContextChars              int     `json:"max_context_chars" env:"RETRIEVAL_MAX_CONTEXT_CHARS" default:"32000" ge:"1" apply:"live"`
	OverlapThreshold             float64 `json:"overlap_threshold" env:"RETRIEVAL_OVERLAP_THRESHOLD" default:"0.6" ge:"0.0" le:"1.0" apply:"live"`
	QueryRewriteEnabled          bool    `json:"query_rewrite_enabled" env:"RETRIEVAL_QUERY_REWRITE_ENABLED" default:"false" apply:"live"`
	QueryRewriteModel            string  `json:"query_rewrite_model" env:"RETRIEVAL_QUERY_REWRITE_MODEL" default:"Qwen/Qwen2.5-7B-Instruct" apply:"live"`
	QueryRewriteNum              int     `json:"query_rewrite_num" env:"RETRIEVAL_QUERY_REWRITE_NUM" default:"3" ge:"1" le:"5" apply:"live"`
	PathIndexEnabled             bool    `json:"path_index_enabled" env:"RETRIEVAL_PATH_INDEX_ENABLED" default:"true" apply:"reindex"`
	PathBoostWeight              float64 `json:"path_boost_weight" env:"RETRIEVAL_PATH_BOOST_WEIGHT" default:"0.5" ge:"0.0" le:"2.0" apply:"live"`
	IntentClassificationEnabled  bool    `json:"intent_classification_enabled" env:"RETRIEVAL_INTENT_CLASSIFICATION_ENABLED" default:"true" apply:"live"`
	IntentProviderEnabled        bool    `json:"intent_provider_enabled" env:"RETRIEVAL_INTENT_PROVIDER_ENABLED" default:"true" apply:"live"`
	IntentProviderBaseURL        string  `json:"intent_provider_base_url" env:"RETRIEVAL_INTENT_PROVIDER_BASE_URL" default:"https://api.typesafe.ai"`
	IntentProviderAPIKey         string  `json:"-" env:"RETRIEVAL_INTENT_PROVIDER_API_KEY" default:""`
	IntentProviderModel          string  `json:"intent_provider_model" env:"RETRIEVAL_INTENT_PROVIDER_MODEL" default:"jev-latest" apply:"live"`
	IntentProviderTimeoutSeconds float64 `json:"intent_provider_timeout_seconds" env:"RETRIEVAL_INTENT_PROVIDER_TIMEOUT_SECONDS" default:"3.0" ge:"0.1" le:"30.0" apply:"live"`
	IntentProviderMinConfidence  float64 `json:"intent_provider_min_confidence" env:"RETRIEVAL_INTENT_PROVIDER_MIN_CONFIDENCE" default:"0.6" ge:"0.0" le:"1.0" apply:"live"`
	IntentProviderCacheSize      int     `json:"intent_provider_cache_size" env:"RETRIEVAL_INTENT_PROVIDER_CACHE_SIZE" default:"1024" ge:"0" le:"65536" apply:"live"`
}
type Zvec struct {
	HNSWM              int `json:"hnsw_m" env:"ZVEC_HNSW_M" default:"32" ge:"4" le:"64" apply:"reindex"`
	HNSWEFConstruction int `json:"hnsw_ef_construction" env:"ZVEC_HNSW_EF_CONSTRUCTION" default:"512" ge:"8" le:"512" apply:"reindex"`
	HNSWEFSearch       int `json:"hnsw_ef_search" env:"ZVEC_HNSW_EF_SEARCH" default:"512" ge:"8" le:"2048" apply:"live"`
}
type Worker struct {
	Enabled     bool `json:"enabled" env:"WORKER_ENABLED" default:"true"`
	Concurrency int  `json:"concurrency" env:"WORKER_CONCURRENCY" default:"2" ge:"1" le:"32"`
	MaxRetries  int  `json:"max_retries" env:"WORKER_MAX_RETRIES" default:"3" ge:"1" le:"10" apply:"live"`
}
type Monitoring struct {
	Enabled                       bool    `json:"enabled" env:"MONITORING_ENABLED" default:"true"`
	FlushIntervalSeconds          float64 `json:"flush_interval_seconds" env:"MONITORING_FLUSH_INTERVAL_SECONDS" default:"5.0" gt:"0"`
	FlushMaxBuffer                int     `json:"flush_max_buffer" env:"MONITORING_FLUSH_MAX_BUFFER" default:"500" ge:"1"`
	ResourceSampleIntervalSeconds float64 `json:"resource_sample_interval_seconds" env:"MONITORING_RESOURCE_SAMPLE_INTERVAL_SECONDS" default:"60.0" gt:"0"`
	RetentionDays                 int     `json:"retention_days" env:"MONITORING_RETENTION_DAYS" default:"30" ge:"1"`
	CleanupIntervalSeconds        float64 `json:"cleanup_interval_seconds" env:"MONITORING_CLEANUP_INTERVAL_SECONDS" default:"3600.0" gt:"0"`
	RetrievalAuditEnabled         bool    `json:"retrieval_audit_enabled" env:"MONITORING_RETRIEVAL_AUDIT_ENABLED" default:"true"`
	StoreQueryText                bool    `json:"store_query_text" env:"MONITORING_STORE_QUERY_TEXT" default:"true" apply:"live"`
}
type Log struct {
	FileEnabled bool   `json:"file_enabled" env:"LOG_FILE_ENABLED" default:"true"`
	FilePath    string `json:"file_path" env:"LOG_FILE_PATH" default:""`
	Rotation    string `json:"rotation" env:"LOG_ROTATION" default:"100 MB"`
	Retention   string `json:"retention" env:"LOG_RETENTION" default:"30 days"`
	FormatJSON  bool   `json:"format_json" env:"LOG_FORMAT_JSON" default:"false"`
	Level       string `json:"level" env:"LOG_LEVEL" default:"INFO"`
}
