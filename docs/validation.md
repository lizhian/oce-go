# 验收与复现

[开始使用](../README.md) · [开发计划](../DEVELOPMENT_PLAN.md) · [CI](https://github.com/lizhian/oce-go/actions/workflows/ci.yml) · [发布记录](https://github.com/lizhian/oce-go/releases)

## SQLite 向量检索

本轮使用 Apple M1 Pro 上的 Linux ARM64 容器，绑定单个 vCPU，CPU 配额 1，内存 1 GiB，禁用交换。设置 `GOMAXPROCS=1` 和 `GOMEMLIMIT=420MiB`。这一上限仅约束容器，宿主机的操作系统和模型不在内。

### 召回耗时

[原始记录](validation/sqlite-linux-arm64.jsonl) 使用合成的 1024 维 FP32 向量，每 10 个代码块另存 1 条路径向量。每档重开数据库，在已知范围内对 12 条独立查询计算穷举参考。计时只覆盖内容 Top-30，范围包含该档的所有文件，排除模型、工作区解析、正文回查和重排。以下为 3 并发。

| 内容向量 | 缓存 MiB | GOGC | 请求数 | P50 ms | P95 ms |
|---:|---:|---:|---:|---:|---:|
| 10,000 | 256 | 100 | 48 | 13.8 | 14.3 |
| 50,000 | 256 | 100 | 48 | 70.3 | 113.3 |
| 50,000 独立复测 | 256 | 100 | 192 | 70.3 | 71.1 |
| 100,000 | 256 | 100 | 48 | 270.8 | 280.3 |
| 100,000 | 0 | 300 | 48 | 420.4 | 467.4 |

5 万条首轮 P95 高于 100 ms 目标，增大样本后达标。直读会反复分配驱动缓冲区，较高的 GOGC 用更多堆空间减少回收次数。开发中使用默认 GOGC 的直读结果曾超过 650 ms，表中直读与缓存组的 GC 设置不同。所有范围的 Recall@10、Recall@30 均为 1。混合读写检查允许分数绝对误差 0.000002，接近同分的名次差异见 `roundoff_ties`。

### 完整服务和旧版对照

- Linux ARM64 本地镜像预置 10 万条合成内容向量和 1 万条路径向量，缓存 256 MiB，GOGC 100，单个后台工作者。固定 checkpoint 连续 3 并发检索 48 次，同时上传 60 个额外文件。HTTP 返回的服务内耗时 P50 329 ms、P95 340 ms。上传文件均已写入两类索引，进程峰值 RSS 597 MiB，容器无 OOM。使用回环地址上的固定模型响应，关闭重排。预置数据使用相同单位向量，结果只用来验证资源与隔离。
- 使用下文固定的 Flask 和 CC Switch 仓库与 ONNX 模型。改造前的本地程序与当前源码分别新建数据库，复用同一份逐文本向量缓存。200 题的前十文件列表与次序一致。两个版本的 Top-1 分别是 47 和 29，平均 nDCG@10 分别为 0.59393 和 0.33542。CC Switch 两版都比历史发布记录低约 0.00018。当前版本与历史记录的 9,030 条块实例摘要一致。
- 旧程序创建临时库并保存工作区和面板覆盖项。新版首次启动拒绝直接读取旧索引，模型请求计数未增加。离线重建、检查并启动后，原 checkpoint 返回相同文本，非索引设置和旧向量目录保留。

## v0.1.0 历史验收

以下 T1 至 T7 记录对应旧版发行包，供对照历史结果使用。文末的构建和复现命令适用于当前源码。

## 固定基线

| 组件 | 版本或提交 |
|---|---|
| OCE | [0.3.1，764c0a7](https://github.com/oce-ai/oce/tree/764c0a7abf8cf321a3ed73b1c0a40a2d99a8a9ea) |
| oce-client | [0.1.0，508dfe3](https://github.com/oce-ai/oce-client/tree/508dfe33cd135a8ad8ed9da290316fcc4b7134d2) |
| oce-admin | [0.1.0，1d85ec3](https://github.com/oce-ai/oce-admin/tree/1d85ec32d85339bfb01b3f4c753c2c6ac729bf1a) |
| 向量 SDK 和原生库 | [zvec-go 0.9.0](https://github.com/zvec-ai/zvec-go/releases/tag/v0.9.0) |
| 语法库 | [tree-sitter-language-pack 1.14.3](https://github.com/xberg-io/tree-sitter-language-pack/releases/tag/v1.14.3)，32 个语法动态库 |
| 存储与解析 | PocketBase 0.40.6、SQLite、go-tree-sitter 0.25.0，依赖锁定于 `go.mod` 和 `go.sum` |

## T1 至 T5

| 检查 | 覆盖和结果 |
|---|---|
| T1 构建与并发 | Go 格式、静态检查、单元和原生集成测试。macOS ARM64 与 Linux AMD64 跑竞态检测。四个平台验证真实动态库、语法解析、向量写删、过滤、重开及损坏缓存修复 |
| T2 协议 | 固定上游与 Go 各执行 51 个记录请求、52 个权限反例及 2 个跨域预检。覆盖全部 28 项操作。成功响应按上游 OpenAPI 校验。稳定字段对照规范化样本，动态指标按结构及语义检查 |
| T3 算法 | 46 个切块和路径样本，覆盖 33 个 AST 语言标识及专用规则。215 个意图与符号样本。另对照查询拆分、RRF、精确候选合并、优先级、八种意图的覆盖选择、换行和带行号文本。确定性分数容差 `1e-10` |
| T4 原版双端 | CLI 和 MCP 进行首轮同步、等待、增删改、重命名、检索、重启、新代和还原回放。独立构建上游管理面板，用 Chromium 检查直连、跨域、凭据创建与复制、重载、GC 预览、八张报表和同源 `/ui/` |
| T5 故障 | 内存及 Redis 调度分别运行故障场景。测试处理中与已就绪时强制结束进程、并发工作区隔离、错误凭据、同维模型变更、16→24 维重建、重建中断、源数据损坏、原文错配、部分写入重放、路径重试上限、GC 中断、停机恢复。真实 Redis 在领取与确认阶段断开再恢复。通过测试库页数上限触发真实 `SQLITE_FULL`，整批事务回滚且恢复容量后可重新上传 |

部分检查使用本地可控的模型响应，便于可重复触发延迟、失败和异常格式。它们验证模型协议和失败分支。真实语义检索另用下述本地模型测试。未对每家商业 LLM、重排提供商及其计费行为逐一实测。

## 真实代码检索

在相同的上游 `oce bench run` 驱动下，两套服务分别从空数据库同步。使用 [Xenova/paraphrase-multilingual-MiniLM-L12-v2](https://huggingface.co/Xenova/paraphrase-multilingual-MiniLM-L12-v2/tree/2c4055b12046f11709e9df2c122e59ffbdc2f900) 的量化 ONNX 模型，384 维，128 token 截断，按 attention mask 聚合后归一化。两侧使用相同的本地服务和逐文本向量缓存，关闭 API 重排、LLM 重排、查询改写和后台 worker，意图使用规则。每个仓库 100 题，单并发。完整摘要见 [quality.json](validation/quality.json)。

| 代码库 | 文件 | 块实例 | 每题前十文件列表及次序相符 | 双方 Top-1 命中 | 双方平均 nDCG@10 |
|---|---:|---:|---:|---:|---:|
| [Flask](https://github.com/pallets/flask/tree/22d924701a6ae2e4cd01e9a15bbaf3946094af65) | 225 | 562 | 100/100 | 47/100 | 0.59393 |
| [CC Switch](https://github.com/farion1231/cc-switch/tree/40cac1a68edf8c9e7b3a89125cf40bb93a348404) | 951 | 8,468 | 100/100 | 29/100 | 0.33560 |

两侧全部 9,030 个块的文件路径、起止行和内容哈希一致。200 题均无请求错误，平均 nDCG@10 差值为 0，达到计划的下降不超过 0.02 的目标。文件列表一致衡量的是移植结果与基线的吻合程度，题库标准答案命中率另见 Top-1 列。换模型、调整切块、开启重排或更换近似索引后结果可能不同。

## T6 向量性能与范围

第一轮在 Apple M1 Pro、32 GiB、macOS 15.7.7、Go 1.27.5 上运行。[原始 JSONL](validation/zvec-darwin-arm64.jsonl) 记录了每档的写入、整理、磁盘、重开、首查、资源采样和延迟。测试工具按 10 万、50 万、100 万累积写入。每个文件有 10 条内容向量，另有一条路径向量。所有向量均为 1024 维 FP32。

工具用 PCG 固定种子生成 512 个主题并加入独立噪声。为每条查询单独累积穷举参考答案，查询向量独立于文档。内容索引使用 HNSW，M=32、构建和查询 ef=512，原生查询线程 4，整理线程 2。每档先整理、关闭、重开，执行一次冷查询，再做范围召回检查与计时。耗时不含网络、模型、SQLite 读取、重排和格式化。

| 内容数量 | 路径数量 | 双索引磁盘 GiB | 进程采样峰值 GiB | 该档整理和关闭 s | 重开 ms | 首次搜索 ms |
|---:|---:|---:|---:|---:|---:|---:|
| 100,000 | 10,000 | 0.464 | 0.632 | 211.0 | 140 | 45 |
| 500,000 | 50,000 | 2.306 | 3.930 | 548.3 | 212 | 191 |
| 1,000,000 | 100,000 | 4.611 | 6.386 | 2,371.8 | 267 | 323 |

峰值为每 500 ms 采集的进程 RSS，可能漏掉短峰值。磁盘统计不含服务数据库、原文、备份、原生库和构建中的临时文件。第一轮三个增量阶段实际批量写向量的耗时约 2.34、8.96、11.60 秒，耗时主要集中在后续图索引整理。

| 内容数量 | 并发 | P50 ms | P95 ms | P99 ms | 查询/秒 |
|---:|---:|---:|---:|---:|---:|
| 100,000 | 1 | 10.70 | 11.11 | 11.25 | 93.62 |
| 100,000 | 4 | 12.56 | 13.86 | 15.39 | 310.53 |
| 100,000 | 8 | 15.88 | 17.47 | 20.12 | 485.91 |
| 500,000 | 1 | 53.46 | 55.91 | 56.23 | 18.68 |
| 500,000 | 4 | 62.23 | 68.30 | 68.89 | 63.28 |
| 500,000 | 8 | 74.57 | 86.84 | 87.53 | 102.01 |
| 1,000,000 | 1 | 100.70 | 107.63 | 172.37 | 9.79 |
| 1,000,000 | 4 | 119.81 | 127.93 | 133.51 | 33.07 |
| 1,000,000 | 8 | 163.24 | 189.64 | 196.16 | 47.60 |

每档每种并发各 48 次计时，使用该档完整文件名单。全部 432 次查询成功。每组样本少，尤其是 P99 只能作为本机测量参考。每个有效范围另跑 24 条合成查询，分别覆盖 1,000、10,000、50,000、100,000 文件中容量允许的范围。各组 Recall@10 和 Recall@30 均为 1，未发现越界结果。该数据分布下超过 Recall@30 ≥ 0.95 的目标，不能推广为任意真实代码向量的召回保证。

原生测试还覆盖文件数 0、1、19,999、20,000、20,001、50,000 和 100,000，包括末批最佳结果及范围外高分。带 `-mixed` 时另用线性查询复核 Top-30，按返回 ID 重新生成原始向量，用 FP64 累加验证分数和名次。允许的绝对误差为 `2e-6`，同分附近的顺序变化独立记录在 `roundoff_ties`。重复及越界始终失败。另有四个并发读者和一名写者，同时插入、删除 24 个非工作区文件的 1,560 条向量，核对删除后不可见。

## T7 安装包和镜像

原生 CI 使用 macOS 15 ARM64、Ubuntu 24.04 AMD64/ARM64、Windows 2025 AMD64。容器在 Linux AMD64 和 ARM64 原生 runner 上构建并运行。流水线检查版本标识、冷启动、上传、检索、进程或容器替换、复用原 checkpoint、无网络加载原生库、只读目录和 noexec 挂载点。Linux 发行程序依赖兼容的 glibc 与系统运行库，镜像使用 Debian trixie。其他 Linux 发行版、Alpine musl、Intel Mac 和 Windows ARM64 未列为首版支持目标。发行程序未使用商业代码签名证书或 Apple 公证。

## 复现

### Go 服务和原生依赖

使用 Go 1.27 和目标平台上的 C 编译器。Windows 可使用带 GCC 的 64 位 MinGW 环境。构建清单见 [tools/prepare](https://github.com/lizhian/oce-go/blob/main/tools/prepare/main.go)。Tree-sitter 需要 CGO。第一次构建会下载并核验本机平台的语法归档。

```sh
make build
make test
make race
go mod verify
CGO_ENABLED=1 go vet ./...
python3 tests/smoke.py
```

Windows PowerShell 等无 Make 的环境执行以下等价命令。

```powershell
$env:CGO_ENABLED = '1'
go run ./tools/prepare
go build -trimpath -o bin/oce-go.exe ./cmd/oce-go
go test ./...
$env:OCE_BIN = 'bin/oce-go.exe'
python tests/smoke.py
```

离线构建可将清单中对应平台的语法包原始归档放入 `OCE_BUILD_CACHE` 指定目录，并预先准备 Go 模块缓存。已发布的程序不需要这些步骤。

### 协议与双端

Python 仅作为上游客户端和对照测试工具。使用隔离环境，安装带 MCP 的固定版客户端和 jsonschema。Redis 测试只对可丢弃的本地 Redis 运行。未提供 `OCE_TEST_REDIS_URL` 时，Go 单测中的真实 Redis 用例会跳过。`redis_failure.py` 单独启动自己的临时 Redis，要求 PATH 中有 `redis-server`。

```sh
python3 -m venv .venv
. .venv/bin/activate
python -m pip install 'opencontextengine-client[mcp] @ git+https://github.com/oce-ai/oce-client.git@508dfe33cd135a8ad8ed9da290316fcc4b7134d2' jsonschema
python tests/contracts.py
python tests/e2e.py
python tests/recovery.py
OCE_TEST_REDIS_URL=redis://127.0.0.1:6379/1 make race
OCE_TEST_REDIS_URL=redis://127.0.0.1:6379/1 python tests/recovery.py
python tests/redis_failure.py
```

设置 `OCE_BIN` 可指定下载的可执行文件。上游侧设置 `OCE_REFERENCE_BIN` 指向独立环境的 `oce`，运行 `python tests/contracts.py --reference --normalized /tmp/oce-contract.json`。当前 CI 通过 `node tests/admin.mjs` 检查内嵌管理面板。具体命令见[工作流](https://github.com/lizhian/oce-go/blob/main/.github/workflows/ci.yml)。

### 真实模型与公开仓库

将两个固定提交的干净仓库检出至 `$OCE_EVAL_ROOT/flask` 和 `$OCE_EVAL_ROOT/cc-switch`。使用上述 Hugging Face 修订下的 `tokenizer.json` 和 `onnx/model_quantized.onnx`，放到 `$OCE_EVAL_ROOT/model/`。脚本会核对两个文件的 SHA-256。准备带 bench 和本地数据库支持的独立 Python OCE，预先配置同版语法包。设置 `OCE_REFERENCE_BIN` 为它的可执行文件或负责设置语法缓存的启动脚本。参考实验使用 numpy 2.5.5、onnxruntime 1.32.0、tokenizers 0.22.2。

```sh
export OCE_EVAL_ID="validation-$(date +%s)"
TOKENIZERS_PARALLELISM=false python tests/reference/quality.py
python tests/reference/compare.py
```

每次使用新的运行标识。对照脚本拒绝复用旧索引，检查基线提交、文件计数、完整块实例列表、每题返回文件和质量阈值。只发布去掉绝对路径和原文后的摘要。只在可信公开语料上运行。

### 向量规模实验

```sh
make prepare
CGO_ENABLED=1 go build -trimpath -o bin/vectorbench ./tools/vectorbench
export GOMAXPROCS=1 GOMEMLIMIT=420MiB
GOGC=100 bin/vectorbench -sizes 10000,50000,100000 -queries 12 -n 48 -mixed
GOGC=100 bin/vectorbench -sizes 50000 -queries 12 -n 192
GOGC=300 bin/vectorbench -sizes 100000 -queries 12 -n 48 -cache 0
```

工具使用独立的临时 SQLite 库，正常结束自动清理。运行时需另行设置容器的 CPU、内存和交换限制。输出的 `disk_bytes` 包含临时数据库中的元数据，`peak_rss` 是整个基准进程每 50 ms 采样的累计峰值。
