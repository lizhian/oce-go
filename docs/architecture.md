# 数据如何从工作区进入检索结果

[开始使用](../README.md) · [接口](api.md) · [配置](configuration.md) · [运维](operations.md)

## 部署边界

每份数据目录由一个 `oce-go serve` 进程独占。原生程序、容器和本机自用的服务共用同一套实现。多个客户端可指向同一实例，工作区通过 checkpoint 和文件集合限定检索范围。一个实例只有一个信任域。知道客户端密钥的设备应当属于同一用户。

```mermaid
flowchart LR
    client["oce-client CLI / MCP"] -->|Bearer| http["PocketBase Router"]
    admin["内嵌管理面板"] -->|Admin Bearer| http
    http --> sync["上传与 checkpoint"]
    http --> search["检索、融合与选择"]
    http --> ops["凭据、清理与报表"]
    sync --> db[("PocketBase / SQLite")]
    db -->|待办补投| jobs["内存队列或 Redis"]
    jobs --> worker["切块与索引"]
    worker -->|代码块和路径| model["嵌入端点"]
    worker -->|向量、块、符号与就绪状态| db
    vec["Go 精确检索与有限缓存"] -->|读取未命中文件| db
    search -->|解析工作集、读取符号和原文| db
    search -->|查询向量| model
    search -->|范围过滤| vec
    search -. 可选 .-> rank["重排与 LLM 端点"]
    ops --> db
    ops --> vec
```

PocketBase 管理启动、迁移、连接池和 HTTP 路由。Go 使用 embed 嵌入内嵌管理面板，运行时若有自定义 `ui/index.html` 则优先使用它。业务表只通过显式注册的 OCE 接口访问。SQLite 保存文件状态、原文、工作区关系以及内容和路径向量。程序通过 CGO 使用 Tree-sitter，通过 `purego` 加载语法动态库。首次启动从可执行文件中提取校验过的依赖到 `runtime/`，依赖不需要在运行时联网下载。

## 同步、去重和切块

1. 上传记录使用原始 UTF-8 字节计算 `blob_name = SHA256(path + content)`。不同路径的同一份内容获得不同文件标识。文本按内容摘要去重，用 gzip 保存完整原文。二进制和忽略路径只保留元数据。
2. 原文引用与 `pending` 状态在同一事务提交。文件重复上传时响应保留输入次序。内存队列最多排队 8,192 项。SQLite 是待办的恢复来源，队列已满或 Redis 暂时不可用时由后台补投。模型请求不占用数据库写事务。
3. 解析前校验原文长度、内容摘要和路径与内容组成的文件标识。结构化文件按解析树边界切块。空白和无有效内容的文件没有内容向量。行号从 1 开始，结束行包含在结果中。超出单行上限的行跳过，避免返回被截断的伪源码。
4. 每个块保存 `content_hash = SHA256(chunk_content)`。同一块在不同文件或不同位置有独立的 occurrence ID，即对 `blob_name\ncontent_hash\nstart_line:end_line` 取 SHA-256。切块窗口重复覆盖同一位置时只保留一个实例。
5. 嵌入输入为 `File: {path}\n\n{chunk_content}`。按数量和字符总量分批，超长输入拆开后按长度加权并归一化。模型响应必须包含正确的个数、位置及维度。向量归一化后与块引用、符号及文件就绪状态在同一事务中发布。单文件向量超过 8 MiB 时，后续批次先写入 `vector_staging`，查询无法访问暂存数据。
6. 路径命中的返回 ID 为 `path_{blob_name}`。路径文档包含路径、文件名、词元以及文件类型相关描述。普通同步中路径索引失败仍允许内容就绪，后台按 `WORKER_MAX_RETRIES` 限制补写次数。重复上传该文件可恢复补写。离线重建要求启用的两套索引都完整。

### 支持的切块规则

33 个 AST 语言标识使用 31 种语法。JavaScript 和 JSX 共用语法，TypeScript 和 TSX 共用 TSX 语法。另外包含用于专用切块的 HTML 解析器。各解析器来源提交与许可见 [third_party/grammars](../third_party/grammars/)。

| 路径或语言 | 处理方式 |
|---|---|
| Bash、C、C++、C#、Clojure、CMake、Dart、Dockerfile、Elixir、Erlang、Go、Haskell、Java、JavaScript、JSX、Julia、Kotlin、Lua、Make、Nim、OCaml、Perl、PHP、Python、R、Ruby、Rust、Scala、SQL、Swift、TypeScript、TSX、Zig | Tree-sitter 结构切块，遇到无法使用的解析结果时回退 |
| Markdown、JSP、Vue、Svelte | 专用的章节、模板或组件切块 |
| HTML、CSS、JSON、YAML、TOML、XML 和其他文本 | 递归文本切块 |

## 查询如何限定范围

`checkpoint_id` 由链 ID 和版本号组成。链保存当前成员，推进操作增减该集合并返回新版本。同链的旧版本号不能用作历史快照。一次查询使用 `(链成员 ∪ added_blobs) − deleted_blobs`。删除参数只影响本次查询。缺少有效范围声明时拒绝请求。声明后集合为空时返回上游的空结果标题。

SQLite 将工作集解析为当前就绪文件的数字 ID。文件 ID 使用自增主键，不回收给其他文件。正常检索和调试检索按各自的授权范围传入已排序文件 ID。连续范围使用区间读取，稀疏范围只读明确列出的文件。符号查询复用同一范围，默认超过 2,000 个文件跳过符号通道。

### 向量存储与扫描

- `chunk_vectors` 按索引代、文件 ID 和起始序号保存 BLOB，每批最多 64 条且不超过 1 MiB。`path_vectors` 每代每文件一条。每条记录由 64 字节标识符及小端 FP32 单位向量组成。
- 单个活动代的内容、路径查询共用一个扫描槽和按字节计费的 LRU。缓存按文件和通道区分，跨工作区共享相同文件。每次先计算缓存命中项，再从 SQLite 流式补足未命中项。一个请求最多接纳一个缓存容量的数据，超过 8 MiB 的单文件向量组只扫描，不保留部分文件。查询、失效及容量调整串行化，等待扫描时可取消请求。
- Go 用点积计算余弦相似度，以最小堆保留 Top-K，分数相同时优先选字典序较小的 ID。缓存是否开启不改变扫描范围。SQL 回查从候选 ID 出发读取当前代的就绪记录，再核对文件范围。

每次扫描开始时从 LRU 队尾移除已到期的文件，遇到未过期项就停止。扫描命中会刷新该文件对应通道的访问时间。默认空闲时限为 30 分钟，设为 0 时只按容量淘汰。服务另有每 5 分钟一次的清理任务，独立于后台索引开关，停服时退出。

规则和可选意图模型控制查询分解、改写、路径检索和选择预算。多路候选按加权 RRF 融合。路径命中增强同一文件已有候选，缺少内容候选时补充首块。普通查询合并精确符号命中并应用源码优先级。可选 API 和 LLM 重排完成后，按置信度、每文件上限、覆盖度、重叠率和字符预算选择结果。格式化阶段按上游分行语义生成 `Path`、`Lines` 和带行号的文本。

## 中断与恢复

- 文件就绪前不可被检索。写事务失败会回滚。下次启动会清除中断遗留的暂存批次。服务开始时从数据库重建队列，清理未完成的删除，并核对向量数量。
- Redis 键按持久化实例 ID 隔离。领取使用待处理、处理中列表和去重集合。网络中断后只回收没有本地工作者持有的任务，确认失败会重试。停用 Redis 后继续使用相同的 SQLite 文件记录。
- 重建在全新代号下写入内容、路径、文件关联和符号索引。验证向量长度、范数和每个 ID 的文件归属，再用固定向量试查。最后在一个数据库事务中激活。未完成代在下次写入启动时标为失败，旧代保持可恢复。细节见[备份和重建](operations.md)。
- GC 先提交删除标记，再由 SQLite 外键级联删除文件对应的各代向量和块引用，清理无引用内容，提交后失效缓存。前次删除中断后可继续处理。备份和旧代目录不受在线 GC 的文件清理保证。

## 对应代码

| 位置 | 职责 |
|---|---|
| `cmd/oce-go`、`internal/app`、`internal/config` | CLI、锁、日志、启动关闭与配置 |
| `internal/api`、`internal/monitoring` | OCE 路由、鉴权、CORS、报表和静态目录 |
| `internal/store`、`internal/queue` | PocketBase 迁移、SQLite 查询、待办和调度 |
| `internal/engine`、`internal/vector` | 索引编排、重建、GC、精确扫描、缓存和校验 |
| `internal/chunking`、`internal/models`、`internal/retrieval` | 切块、模型协议、意图、排序和格式化 |
| `internal/native`、`tools/prepare` | 原生依赖下载、构建和加载 |
