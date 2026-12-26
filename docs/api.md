# HTTP 接口

[开始使用](../README.md) · [配置](configuration.md) · [运维](operations.md)

兼容基线为 [OCE 0.3.1](https://github.com/oce-ai/oce/tree/764c0a7abf8cf321a3ed73b1c0a40a2d99a8a9ea)。仓库的 [OpenAPI 快照](https://github.com/lizhian/oce-go/blob/main/testdata/upstream/openapi.json) 由固定版本的上游应用生成。Go 服务提供下表操作和同源管理面板。当前源码构建的 `GET /` 跳转至 `/ui/`，页面与静态资源公开，管理数据始终需要密钥。公开的 `/version` 返回兼容版本，运行 `oce-go version` 查询实际构建标识。

| 范围 | 鉴权 |
|---|---|
| `GET /health`、`GET /version` | 公开 |
| 五个同步和检索操作 | `Authorization: Bearer <API_KEY>` |
| 所有 `/admin/` 操作 | `Authorization: Bearer <ADMIN_API_KEY>`。未单独设置管理密钥时沿用客户端密钥 |

POST 和 PATCH 请求使用 JSON。请求体上限为 128 MiB。浏览器跨域时按 `CORS_ORIGINS` 检查来源，允许 `Authorization`、`Content-Type` 和对应方法。管理端返回的凭据只有 `api_key_last4`，没有完整密钥。

## 最小调用流程

1. 以 `POST /batch-upload` 上传这个文件，取回数组 `blob_names`。上传成功表示文件已接收，异步索引可能仍在进行。

```json
{"blobs":[{"path":"checkout.py","content":"def calculate_total(items):\n    return sum(items)\n"}]}
```

2. 使用返回的文件标识创建工作集，发送 `POST /checkpoint-blobs`。响应中的 `new_checkpoint_id` 用于后续增量同步和检索。示例中的尖括号需要替换成实际值。

```json
{"blobs":{"added_blobs":["<blob_name>"],"deleted_blobs":[]}}
```

3. 发送 `POST /find-missing` 检查状态。`unknown_memory_names` 表示服务还没有该文件，`nonindexed_blob_names` 表示文件尚未就绪。两组都为空再查询。超时后先查队列与模型日志，避免无限轮询。

```json
{"mem_object_names":["<blob_name>"]}
```

4. 发送 `POST /agents/codebase-retrieval`。`formatted_retrieval` 包含路径、行号和源码。还会返回 `codebase_retrieval_elapsed_ms` 及 `codebase_retrieval_total_tokens`。没有命中时保留固定标题 `The following code sections were retrieved:`。

```json
{"information_request":"Where is calculate_total defined?","blobs":{"checkpoint_id":"<new_checkpoint_id>"}}
```

增量检索可同时传入 `checkpoint_id`、`added_blobs` 和 `deleted_blobs`，本次查询不改变链成员。要保存增量，另行调用 `/checkpoint-blobs` 并保留返回的新令牌。`/agents/blob-status` 通过 `checkpoint_not_found` 返回失效链状态。服务迁移时出现 `[NEEDS_RESET]` 应核对服务器和工作区的对应关系，另建客户端状态后再同步。

## 操作清单

| 编号 | 方法 | 路径 | 协议要点 |
|---|---|---|---|
| A01 | GET | `/health` | 公开，返回 status=ok |
| A02 | GET | `/version` | 公开，保持 name=oce 及兼容版本格式，验证客户端版本提示 |
| A03 | POST | `/find-missing` | 区分 unknown_memory_names 与 nonindexed_blob_names，保持顺序 |
| A04 | POST | `/batch-upload` | blob_names 与客户端计算值逐项相同，覆盖携带 checkpoint 及重复提交 |
| A05 | POST | `/checkpoint-blobs` | 新建、推进、增减冲突、返回 new_checkpoint_id，缺链 404 |
| A06 | POST | `/agents/blob-status` | unknown、nonindexed 分离，非法或失效链通过 checkpoint_not_found 表达 |
| A07 | POST | `/agents/codebase-retrieval` | formatted_retrieval、codebase_retrieval_elapsed_ms、codebase_retrieval_total_tokens，范围与错误精确匹配 |
| A08 | GET | `/admin/credentials` | 列表、空值及 api_key_last4，无明文 |
| A09 | POST | `/admin/credentials` | 创建 201，唯一约束冲突 409 |
| A10 | PATCH | `/admin/credentials/{credential_id}` | 部分更新，缺省和 null 保留原字段，404 和 409 |
| A11 | DELETE | `/admin/credentials/{credential_id}` | 成功 204 且无响应体，缺失 404 |
| A12 | POST | `/admin/credentials/{credential_id}/duplicate` | 复制 201，未指定密钥时继承，验证覆盖与冲突 |
| A13 | POST | `/admin/credentials/reload` | 检查 reloaded、pool_size、reason，失败时旧配置继续有效 |
| A14 | GET | `/admin/queue` | enabled、main_size、inflight、db_pending 与实际任务对应 |
| A15 | POST | `/admin/queue/reset` | worker 运行时 409，停止后验证 sync、purge 和 requeue |
| A16 | POST | `/admin/queue/requeue-stale` | 过期待办阈值、数量限制与在途去重 |
| A17 | POST | `/admin/gc` | 默认 dry_run=true、30 天、上限 1000，实删结果与预览可核对 |
| A18 | GET | `/admin/stats` | 默认窗口 24 小时，汇总、空样本与分位数 |
| A19 | GET | `/admin/reports/api-calls` | 成功、错误、时间分桶和延迟 |
| A20 | GET | `/admin/reports/retrieval` | 次数、空结果与阶段耗时 |
| A21 | GET | `/admin/reports/retrieval/slow-queries` | 排序、窗口、行数限制和查询文本策略 |
| A22 | GET | `/admin/reports/retrieval/empty-queries` | 仅含空结果记录，验证时间边界 |
| A23 | GET | `/admin/reports/tokens` | 分种类和模型聚合，缺少 usage 不阻塞请求 |
| A24 | GET | `/admin/reports/index-inventory` | 数量与 SQLite 实际状态一致 |
| A25 | GET | `/admin/reports/resources` | CPU、内存和磁盘采样，空样本兼容 |
| A26 | GET | `/admin/reports/storage` | SQLite 文件、表大小、活动代向量数量与缓存统计 |
| A27 | GET | `/admin/bench/retrieval-config` | 管理鉴权后默认 409，显式开启才能读取 generation 和 effective |
| A28 | POST | `/admin/bench/retrieval-config` | 默认 409，开启后检查白名单、类型转换、越界 422、原子更新和回读 |

## 管理与诊断

- 管理凭据按类型分为 `embed`、`rerank`、`llm_rerank`、`query_rewrite` 和 `intent`。最小创建字段是 `kind`、`name`、`api_key`。复制时新建记录，未提供的字段从已有记录继承。保存后执行 `POST /admin/credentials/reload`，检查响应中的 `reloaded` 和 `reason`。
- `/admin/queue` 展示队列和持久待办，`main_size` 是等待领取数量，`inflight` 覆盖去重集合中的等待及处理任务。重置前需停用 worker。过期待办可通过 `requeue-stale` 补投。已达到失败上限的文件应在修复模型后重新上传或离线重建。
- 报表默认观察 24 小时，可用 `window_hours` 调整到 1–720 小时。时间桶使用 `bucket=hour` 或 `bucket=day`。慢查询及空查询列表默认 `limit=50`，最多 500 条。指标异步刷新，刚写入时可能暂时看不到。库存和存储报告读取当前存储。
- 评测配置默认返回 409。设置 `OCE_BENCH_HOT_CONFIG=allow` 并重启后，可通过 GET 读取 `generation` 与 `effective`，POST 临时更新参数，例如 `{"retrieval":{"final_select_k":5},"milvus":{"hnsw_ef_search":256}}`。更新只影响当前进程。测试完成后请关闭该开关。
- 密钥缺失或不匹配返回 401。无有效范围或令牌格式错误返回 400。检索时链丢失返回 404。重复凭据和受维护开关限制的操作返回 409。参数校验失败返回 422。模型配置与当前索引不兼容时数据操作返回 503。常规错误信息位于 `detail`。

## 已知边界

按上游保留 `milvus` 请求字段和向量报表字段。`milvus.hnsw_ef_search` 仅供旧评测工具读写，不参与计算。`vector.collections` 返回活动代的向量条数和 FP32 估算字节数。`vector.file_bytes` 包含各代两张向量表的占用，已计入 SQLite 总量。`vector.cache` 返回 `capacity_bytes`、`used_bytes`、`ttl_minutes`、`hits`、`misses`、`evictions`（容量淘汰）和 `expirations`（空闲过期）。计数按文件与通道累计，重启后归零。校验错误会避免回显上传的源码。兼容测试包含上表所有成功路径和选定的错误场景。上游框架对任意畸形 JSON、类型转换或错误详情的每一个分支没有逐一穷举。

## 管理设置

这两个 oce-go 扩展接口都需要管理密钥，无需开启评测开关。

- `GET /admin/settings` 返回 `settings` 数组。每项包含参数名 `key`、分组 `group`、类型 `type`、当前值 `value`、可编辑标志 `editable` 和是否存在面板保存值 `overridden`。数值可带 `min`、`max` 或 `exclusiveMin`。生效方式 `mode` 分为 `live`（即时）、`restart`（需重启）、`reindex`（需重建）、`credential`（凭据覆盖）和 `secret`（脱敏）。
- `PATCH /admin/settings` 仅提交改动的字段。请按原类型传入 JSON 数字、布尔值或字符串，用 `null` 清除该字段的面板保存值。成功时返回更新后的完整列表。空对象、未知参数、只读参数、类型错误或越界均返回 422。整批校验和数据库事务均成功后才切换运行配置。

例如，修改检索候选数并将重排开关恢复为启动时的配置。

```json
{"RETRIEVAL_DEFAULT_TOP_K":20,"RERANK_ENABLED":null}
```

## 工作区索引

以下为 oce-go 扩展。客户端可在 `POST /checkpoint-blobs` 请求中增加与 `blobs` 同级的 `workspace`，返回值不变。

```json
{
  "blobs": {"added_blobs": ["<blob_name>"]},
  "workspace": {"project": "demo", "branch": "feat/search", "worktree": "/code/demo-search"}
}
```

项目、分支、路径分别最多 256、512、4096 个字符。字段仅作展示，服务不会访问该路径。传入对象会替换整组标识。原版客户端省略该对象时沿用上次标识，若版本变化，页面提示重新确认。

以下三个接口均需管理密钥。`{chain}` 是 checkpoint 令牌中冒号前的链 ID。

- `GET /admin/workspaces` 返回 `workspaces` 数组，按同步时间倒序。每条链只展示当前成员，跨链共享的文件在各链分别计数。未提交到 checkpoint 的上传不在其中。文件总数为已就绪、待索引、失败、缺失、已跳过之和。路径待补是已就绪文件的子集，代码块只计当前生效代。
- `GET /admin/workspaces/{chain}/files?page=1&status=ready&q=src` 返回 `files`、`total`、`page`、`page_size`。每页 50 条，按路径和 blob 名排序。可选状态为 `ready`、`pending`、`error`、`missing`、`skipped`、`path_pending`。搜索按路径子串匹配，未上传的文件按 blob 名匹配。
- `PATCH /admin/workspaces/{chain}` 接收 `{"version":1,"workspace":{"project":"demo","branch":"main","worktree":"/code/demo"}}`。版本来自列表，链不存在返回 404，版本过期返回 409。保存仅变更标识，不影响检索范围、同步时间或垃圾回收。

## 检索调试

以下两个接口均需管理密钥，仅供管理面板及诊断排查使用，不会写入生产检索指标（`metrics` 表中的 `search` 记录），也不会修改运行时配置。

- `GET /admin/retrieval/debug` 返回 `workspaces` 工作区列表和当前生效的 `config` 摘要（`default_top_k`、`final_select_k`、`vector_threshold`、`confidence_floor`、`rerank_enabled`、`llm_rerank_enabled`、`query_rewrite_enabled`、`path_index_enabled`、`intent_classification_enabled`、`embed_model`、`rerank_model`、`blocked`）。
- `POST /admin/retrieval/debug` 接收 `query`（去除首尾空白后 1–16384 个字符）、可选 `chain`（留空时在全部已就绪文件中检索），以及仅本次生效的调优参数：`default_top_k`（1–200）、`final_select_k`（1–50）、`vector_threshold`（0–1）、`confidence_floor`（0–1）、`skip_rerank`（跳过 Rerank 模型调用）、`skip_path_boost`（关闭路径加权）。参数越界返回 422，指定链不存在返回 404。返回 `query`、`scope_size`、`elapsed_ms`、`total_tokens`、`intent`、`intent_source`、`intent_decision_reason`、`path_boosted`、`stages`、`trace`（提取符号、查询变体及各阶段命中数）、`hits`（按最终排序编号的片段明细）和 `formatted_retrieval`（与正式检索一致的格式化输出）。
