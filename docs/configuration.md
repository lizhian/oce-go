# 配置对照

[开始使用](../README.md) · [HTTP](api.md) · [运维](operations.md)

## 先确定有效配置

`oce-go init` 在数据目录写入 `.env`，不会覆盖已有文件。`serve` 首次运行也能初始化。默认数据目录为 `~/.oce-go`。配置优先级从高到低为命令行 `--host` 和 `--port`、显式 `--env-file`、进程环境、数据目录 `.env`、内置默认值。`--data-dir` 选择数据目录。布尔量接受 `true/false`、`1/0`、`on/off`、`yes/no`。

实际模型参数还会受管理面板影响。有效数据库凭据按 `priority` 升序、`id` 升序选择同一类型的第一条。嵌入和 API 重排凭据应同时填入模型和端点。没有有效凭据时使用环境配置。在「凭据」中保存后执行重载并检查 `reloaded`，失败时在用配置保持不变。冷启动发现不兼容时，管理端可用，数据接口返回 503。先修正错误凭据再重载，或停止服务重建。

`API_KEY` 用于客户端，`ADMIN_API_KEY` 用于管理员。建议独立设置两者。`EMBED_API_KEY`、`RERANK_API_KEY` 和 `LLM_API_KEY` 是提供给各模型服务的密钥，与前两者用途不同。重排密钥为空时会回退到环境中的嵌入密钥。使用不同提供商时明确设置重排密钥或关闭重排。跨域白名单填写完整来源，以逗号分隔，例如 `https://oce-ai.github.io,http://localhost:5173`。只信任你愿意交给管理密钥的页面。

默认无 Redis。需要时配置 `REDIS_URL=redis://127.0.0.1:6379/0`，该地址应指向可用的专用 Redis。显式启用时，启动连不上 Redis 会报错退出。运行过程中断连时，已保存的上传由 SQLite 保留。重连后自动补投。独立建库的实例有不同队列标识，同一备份的副本共享标识，并行演练时应使用隔离的 Redis 或清空 `REDIS_URL`。

## 在管理面板修改设置

打开内嵌面板的「设置」，按参数名或中文说明搜索。只有支持即时生效的参数才能编辑。点击「保存并生效」后，新请求使用新值，进行中的请求继续使用原配置。修改按字段保存在当前数据目录的 SQLite 数据库中，无需改写 `.env` 或开启评测接口。使用 Docker 时请保留数据卷。

同一字段优先采用已生效的模型凭据，其次是面板保存值，再次是启动时读取的配置。点击「恢复默认」并保存会删除该字段的面板覆盖，恢复到本次启动时读取的值。此后重启也会重新采纳环境或文件中的配置。凭据覆盖的字段需在「凭据」中修改并重载。单独保存设置不会激活尚未重载的凭据。

密钥、Redis 连接串、代理地址均脱敏且只读。为避免把现有密钥转发到新地址，设置页禁止改写模型服务端点。改变索引内容或结构的参数也保持只读，包括可在评测时临时关闭的路径索引。评测接口的临时改动不会随其他字段一起持久化。

## 模型约定

| 用途 | 请求 | 默认行为 |
|---|---|---|
| 内容、文件路径和查询向量 | 向 `/embeddings` 发模型名、字符串数组、`dimensions` 及 `encoding_format=float`。按 `data[].index` 还原结果次序 | 默认本机端口 8994。要取得检索结果需提供可用嵌入服务。关闭嵌入时，有有效块的文件继续等待 |
| 专用重排 | 向 `/rerank` 发送 `query`、`documents`、`top_n` 和模型名 | 默认开启。缺少重排服务时可设 `RERANK_ENABLED=false` |
| LLM 重排和查询改写 | OpenAI 风格 `/chat/completions`，分别由 `LLM_RERANK_ENABLED` 和 `RETRIEVAL_QUERY_REWRITE_ENABLED` 控制 | 两项默认关闭。缺少有效结果时保留原查询或候选 |
| 查询意图 | 硬规则先判定，必要时使用已配置的意图服务或 LLM | 无有效凭据或结果置信度不足时使用规则 |

端点可以填写完整接口路径。`EMBED_MODEL` 与维度必须相符。相同维度的不同模型也会产生不同向量空间。若提供商在原 URL 和模型名称下替换了模型，服务无法自动察觉，请手动重建。批大小、并发和超时只改变请求执行方式。输入上限与重叠会改变向量内容。

## 如何读取下表

- “面板”表示可在设置页保存并即时生效，生效中的凭据覆盖此字段时除外。文件和环境变量的修改在重启后生效。表中“重建”表示已有文本索引时还需运行 `oce-go reindex`。
- “可重载”表示相应模型凭据可通过管理端更新。配置文件本身不会被热读取。现有索引与新凭据不兼容时拒绝切换。
- “评测”表示可通过 `/admin/bench/retrieval-config` 临时更新，重启后还原。仅在显式设置 `OCE_BENCH_HOT_CONFIG=allow` 时开放。管理密钥始终必需。凭据覆盖的参数以实际选中的凭据为准。
- 兼容接口里的 `milvus.hnsw_ef_search` 仅校验并回显，不参与精确检索，`flags` 控制两种重排开关。路径索引在启动时未建，则无法通过热更新打开。持久更改路径索引开关需要重建。
- `EMBED_INPUT_OVERLAP_CHARS` 必须小于 `EMBED_MAX_INPUT_CHARS`。`CHUNK_RECURSIVE_OVERLAP` 必须小于 `CHUNK_RECURSIVE_SIZE`。文件日志轮换用正整数 MB，保留期用正整数 days 或 files。
- Compose 的 `OCE_IMAGE` 和 `OCE_PORT` 只影响镜像名和宿主端口。容器内固定监听 `0.0.0.0:8986`。宿主机地址默认使用 `host.docker.internal`。其余 Compose 配置可在同目录的私有 `.env` 中传入。

## 环境变量

### 服务与鉴权

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `HOST` | `127.0.0.1` | 文本 | 重启 |
| `PORT` | `8986` | 整数 ≥1 ≤65535 | 重启 |
| `API_KEY` | 首次生成 | 文本 | 重启 |
| `ADMIN_API_KEY` | 沿用 API_KEY | 文本 | 重启 |
| `CORS_ORIGINS` | 空 | 文本 | 重启 |
| `REDIS_URL` | 空，使用内存 | 文本 | 重启 |
| `REDIS_QUEUE_NAME` | `oce-go:embed_queue` | 文本 | 重启 |
| `OCE_BENCH_HOT_CONFIG` | 空，关闭 | 文本 | 重启 |

### 嵌入

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `EMBED_ENABLED` | `true` | 布尔 | 面板 |
| `EMBED_ENDPOINT` | `http://127.0.0.1:8994/v1/embeddings` | 文本 | 重建 |
| `EMBED_API_KEY` | `sk-oce-llama-server` | 文本 | 重启，可重载 |
| `EMBED_MODEL` | `f2llm-v2-0.6b` | 文本 | 重建 |
| `EMBED_DIMENSIONS` | `1024` | 整数 ≥1 ≤65536 | 重建 |
| `EMBED_MAX_BATCH_SIZE` | `32` | 整数 ≥1 ≤256 | 面板、可重载 |
| `EMBED_MAX_BATCH_CHARS` | `32000` | 整数 ≥1 | 面板、可重载 |
| `EMBED_MAX_INPUT_CHARS` | `8000` | 整数 ≥1 | 重建 |
| `EMBED_INPUT_OVERLAP_CHARS` | `400` | 整数 ≥0 | 重建 |
| `EMBED_MAX_CONCURRENCY` | `4` | 整数 ≥1 ≤32 | 重启 |
| `EMBED_TIMEOUT_SECONDS` | `60.0` | 数值 >0 | 面板、可重载 |
| `EMBED_PROXY` | 空 | 文本 | 重启 |
| `EMBED_QUERY_INSTRUCTION` | 空 | 文本 | 重建 |

### API 重排

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `RERANK_ENABLED` | `true` | 布尔 | 面板、评测 |
| `RERANK_ENDPOINT` | `http://127.0.0.1:8994/v1/rerank` | 文本 | 重启，可重载 |
| `RERANK_API_KEY` | 沿用环境中的 EMBED_API_KEY | 文本 | 重启，可重载 |
| `RERANK_MODEL` | `jina-reranker-v3.5` | 文本 | 面板、可重载 |
| `RERANK_TOP_N` | `10` | 整数 ≥1 ≤100 | 面板、评测、可重载 |
| `RERANK_MIN_SCORE` | `0.05` | 数值 ≥0.0 ≤1.0 | 面板、评测、可重载 |
| `RERANK_TIMEOUT_SECONDS` | `60.0` | 数值 >0 | 面板、可重载 |

### LLM

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `LLM_RERANK_ENABLED` | `false` | 布尔 | 面板、评测 |
| `LLM_MODEL` | `Qwen/Qwen2.5-7B-Instruct` | 文本 | 面板、可重载 |
| `LLM_API_KEY` | 空 | 文本 | 重启，可重载 |
| `LLM_BASE_URL` | `https://api.siliconflow.cn/v1` | 文本 | 重启 |
| `LLM_PROXY` | 空 | 文本 | 重启 |
| `LLM_MAX_CANDIDATES` | `50` | 整数 ≥10 ≤100 | 面板、可重载 |
| `LLM_OUTPUT_TOP_K` | `10` | 整数 ≥1 ≤50 | 面板、可重载 |
| `LLM_SNIPPET_CHARS` | `1600` | 整数 ≥200 ≤4000 | 面板、可重载 |
| `LLM_TPM_LIMIT` | `0` | 整数 ≥0 | 面板、可重载 |

### 切块

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `CHUNK_RECURSIVE_SIZE` | `6000` | 整数 ≥1 | 重建 |
| `CHUNK_RECURSIVE_OVERLAP` | `200` | 整数 ≥0 | 重建 |
| `CHUNK_AST_MAX_SIZE` | `1500` | 整数 ≥1 | 重建 |
| `CHUNK_AST_OVERLAP` | `0` | 整数 ≥0 | 重建 |

### 检索

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `RETRIEVAL_DEFAULT_TOP_K` | `30` | 整数 ≥1 ≤200 | 面板、评测 |
| `RETRIEVAL_VECTOR_THRESHOLD` | `0.0` | 数值 ≥0.0 ≤1.0 | 面板、评测 |
| `RETRIEVAL_FINAL_SELECT_K` | `10` | 整数 ≥1 ≤50 | 面板、评测 |
| `RETRIEVAL_RRF_K` | `60` | 整数 ≥1 | 面板、评测 |
| `RETRIEVAL_CONFIDENCE_FLOOR` | `0.0` | 数值 ≥0.0 ≤1.0 | 面板、评测 |
| `RETRIEVAL_EXACT_MAX_SCOPE_BLOBS` | `2000` | 整数 ≥0 | 面板、评测 |
| `RETRIEVAL_EXACT_TIMEOUT_SECONDS` | `2.0` | 数值 >0.0 | 面板、评测 |
| `RETRIEVAL_QUERY_DECOMPOSITION_ENABLED` | `true` | 布尔 | 面板、评测 |
| `RETRIEVAL_QUERY_MAX_QUERIES` | `4` | 整数 ≥1 ≤8 | 面板、评测 |
| `RETRIEVAL_QUERY_MIN_FACET_CHARS` | `8` | 整数 ≥1 | 面板、评测 |
| `RETRIEVAL_QUERY_FACET_WEIGHT` | `0.75` | 数值 >0.0 ≤1.0 | 面板、评测 |
| `RETRIEVAL_PER_QUERY_TOP_K` | `20` | 整数 ≥1 ≤100 | 面板、评测 |
| `RETRIEVAL_MAX_CHUNKS_PER_PATH` | `2` | 整数 ≥1 ≤20 | 面板、评测 |
| `RETRIEVAL_MAX_CONTEXT_CHARS` | `32000` | 整数 ≥1 | 面板、评测 |
| `RETRIEVAL_OVERLAP_THRESHOLD` | `0.6` | 数值 ≥0.0 ≤1.0 | 面板、评测 |
| `RETRIEVAL_QUERY_REWRITE_ENABLED` | `false` | 布尔 | 面板、评测 |
| `RETRIEVAL_QUERY_REWRITE_MODEL` | `Qwen/Qwen2.5-7B-Instruct` | 文本 | 面板、评测 |
| `RETRIEVAL_QUERY_REWRITE_NUM` | `3` | 整数 ≥1 ≤5 | 面板、评测 |
| `RETRIEVAL_PATH_INDEX_ENABLED` | `true` | 布尔 | 重建，可临时关闭 |
| `RETRIEVAL_PATH_BOOST_WEIGHT` | `0.5` | 数值 ≥0.0 ≤2.0 | 面板、评测 |
| `RETRIEVAL_INTENT_CLASSIFICATION_ENABLED` | `true` | 布尔 | 面板、评测 |
| `RETRIEVAL_INTENT_PROVIDER_ENABLED` | `true` | 布尔 | 面板、评测 |
| `RETRIEVAL_INTENT_PROVIDER_BASE_URL` | `https://api.typesafe.ai` | 文本 | 评测或重启 |
| `RETRIEVAL_INTENT_PROVIDER_API_KEY` | 空 | 文本 | 重启 |
| `RETRIEVAL_INTENT_PROVIDER_MODEL` | `jev-latest` | 文本 | 面板、评测 |
| `RETRIEVAL_INTENT_PROVIDER_TIMEOUT_SECONDS` | `3.0` | 数值 ≥0.1 ≤30.0 | 面板、评测 |
| `RETRIEVAL_INTENT_PROVIDER_MIN_CONFIDENCE` | `0.6` | 数值 ≥0.0 ≤1.0 | 面板、评测 |
| `RETRIEVAL_INTENT_PROVIDER_CACHE_SIZE` | `1024` | 整数 ≥0 ≤65536 | 面板、评测 |

### 向量缓存

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `VECTOR_CACHE_SIZE_MB` | `256` | 整数 0–1048576，单位 MiB | 面板 |
| `VECTOR_CACHE_TTL_MINUTES` | `30` | 整数 0–153722867，单位分钟 | 面板 |

空闲时间从载入或上一次命中开始计算。内容向量和路径向量各自计时。到期后的首次查询从 SQLite 读取，后台每 5 分钟清理一次无人访问的过期项。缩短时限后立即按新时限清理。`VECTOR_CACHE_TTL_MINUTES=0` 关闭空闲过期，容量淘汰仍然生效。淘汰或过期只释放缓存引用，SQLite 数据保留。Go 回收内存后进程 RSS 可能延迟下降。

两类向量共享预算，按文件加载。缩小容量会淘汰最近最少使用的文件。设为 0 会清空 Go 缓存，后续从 SQLite 分批读取。调整容量无需重建或重新调用模型。缓存包含向量、标识符及管理开销估算，进程还需为 SQLite、解析、模型响应和在途请求留出内存。

**1 核 1 GiB 示例。** 使用外部模型，在服务配置中设置 `WORKER_CONCURRENCY=1`，从默认 256 MiB 缓存开始。若整机还运行其他进程，可先降到 128 MiB。建议从以下启动参数开始观察实际 RSS、查询延迟和缓存命中率。

```sh
GOMAXPROCS=1 GOMEMLIMIT=420MiB ./oce-go serve
```

Go 运行时在程序读取数据目录的 `.env` 之前启动。原生部署应在进程环境中设置上述变量，Compose 可用项目目录的 `.env` 注入。Go 内存软限制不能替代容器的内存上限。若多个请求同时使用查询拆分，实际扫描次数可能超过请求数。

### 队列

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `WORKER_ENABLED` | `true` | 布尔 | 重启 |
| `WORKER_CONCURRENCY` | `2` | 整数 ≥1 ≤32 | 重启 |
| `WORKER_MAX_RETRIES` | `3` | 整数 ≥1 ≤10 | 面板 |

### 监控

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `MONITORING_ENABLED` | `true` | 布尔 | 重启 |
| `MONITORING_FLUSH_INTERVAL_SECONDS` | `5.0` | 数值 >0 | 重启 |
| `MONITORING_FLUSH_MAX_BUFFER` | `500` | 整数 ≥1 | 重启 |
| `MONITORING_RESOURCE_SAMPLE_INTERVAL_SECONDS` | `60.0` | 数值 >0 | 重启 |
| `MONITORING_RETENTION_DAYS` | `30` | 整数 ≥1 | 重启 |
| `MONITORING_CLEANUP_INTERVAL_SECONDS` | `3600.0` | 数值 >0 | 重启 |
| `MONITORING_RETRIEVAL_AUDIT_ENABLED` | `true` | 布尔 | 重启 |
| `MONITORING_STORE_QUERY_TEXT` | `true` | 布尔 | 面板 |

### 日志

| 名称 | 默认值 | 类型或范围 | 生效方式 |
|---|---|---|---|
| `LOG_FILE_ENABLED` | `true` | 布尔 | 重启 |
| `LOG_FILE_PATH` | 数据目录下 logs/oce-go.log | 文本 | 重启 |
| `LOG_ROTATION` | `100 MB` | 文本 | 重启 |
| `LOG_RETENTION` | `30 days` | 文本 | 重启 |
| `LOG_FORMAT_JSON` | `false` | 布尔 | 重启 |
| `LOG_LEVEL` | `INFO` | 文本 | 重启 |
