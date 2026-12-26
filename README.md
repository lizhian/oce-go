# oce-go

[English](README.en.md) · [下载 v0.2.0](https://github.com/lizhian/oce-go/releases/tag/v0.2.0) · [配置](docs/configuration.md) · [运维](docs/operations.md) · [验证记录](docs/validation.md)

oce-go 是面向个人自用的 Go 代码检索服务。可以让多台设备上的原版 [oce-client](https://github.com/oce-ai/oce-client) 共用一个实例，按工作区检索代码，用 [oce-admin](https://github.com/oce-ai/oce-admin) 配置模型及查看报表。

服务内嵌 PocketBase、SQLite 和 Tree-sitter。SQLite 保存代码与向量，Go 在当前工作区中精确计算余弦相似度。默认由内存队列调度任务，SQLite 保存待办。需要 Redis 时再设置 `REDIS_URL`。原生程序和 Docker 镜像运行同一服务，服务端无需 Python。

**从 v0.1.0 升级时请注意，v0.2.0 改用 SQLite 存储向量。** 已有数据请先[停服备份并离线重建](docs/operations.md#从旧版-oce-go-升级)，重建会重新调用嵌入模型。新目录可直接初始化。

内容和路径向量共享 `VECTOR_CACHE_SIZE_MB=256` MiB 的按需缓存。设为 0 时从 SQLite 分批扫描。默认空闲 30 分钟过期，每次命中重新计时。`VECTOR_CACHE_TTL_MINUTES=0` 可关闭空闲过期，保留容量淘汰。在 1 核 1 GiB 上建议使用外部模型，参见[资源配置](docs/configuration.md#向量缓存)。

**开始前需要一个可用的文本嵌入服务。** 安装包包含检索代码和解析器，模型由你提供。首次同步会向配置的模型端点发送文件路径和代码片段。使用远程模型前请确认可以发送这些内容，模型服务可能计费。

## 用原生程序启动

从 [GitHub Releases](https://github.com/lizhian/oce-go/releases) 下载与你系统对应的包，按 `SHA256SUMS` 校验，解压并进入包内目录。

| 系统 | 选择的包 |
|---|---|
| macOS，Apple Silicon | `oce-go-v0.2.0-darwin-arm64.tar.gz` |
| Linux，x86-64 | `oce-go-v0.2.0-linux-amd64.tar.gz` |
| Linux，ARM64 | `oce-go-v0.2.0-linux-arm64.tar.gz` |
| Windows，x86-64 | `oce-go-v0.2.0-windows-amd64.zip` |

```sh
./oce-go version
./oce-go init
```

Windows 使用 `.\oce-go.exe`。首次初始化在用户主目录的 `.oce-go/.env` 里生成随机 `API_KEY`。保留这个密钥，按实际模型编辑同一文件。下面的例子连接本机 1024 维模型，并关闭可选的重排。

```dotenv
EMBED_ENDPOINT=http://127.0.0.1:8994/v1/embeddings
EMBED_MODEL=f2llm-v2-0.6b
EMBED_DIMENSIONS=1024
RERANK_ENABLED=false
```

若模型要求鉴权，同时设置 `EMBED_API_KEY`。接口需支持批量字符串输入、`dimensions` 和浮点向量输出。`doctor` 会用固定测试文本调用嵌入接口，检查返回维度。实际使用中请在服务停止时执行它。

```sh
./oce-go doctor
./oce-go serve
```

在另一个终端执行 `curl http://127.0.0.1:8986/health`，应得到 `{"status":"ok"}`。健康接口只表示 HTTP 服务已启动。若要自定义数据目录，给上述每条命令传相同的 `--data-dir PATH`。

## 用官方客户端同步和检索

已装好原版 CLI 的用户可直接设置连接信息。下例用独立的小工作区演示，避免第一次就上传整个仓库。适用于 macOS 和 Linux 自带的 shell。

```sh
export OCE_API_URL=http://127.0.0.1:8986
export OCE_API_KEY="$(sed -n 's/^API_KEY=//p' "$HOME/.oce-go/.env")"
demo="$(mktemp -d)"
mkdir "$demo/work"
printf 'def calculate_total(items):\n    return sum(items)\n' > "$demo/work/checkout.py"
oce-client --root "$demo/work" --state-path "$demo/client.db" sync
oce-client --root "$demo/work" --state-path "$demo/client.db" retrieve 'Where is calculate_total defined?'
```

索引就绪后应能看到 `Path: checkout.py`、行号和函数内容。模型较慢时稍后重试。每个真实工作区使用独立的状态文件。接入 MCP 时，在宿主中配置相同的 `OCE_API_URL` 和 `OCE_API_KEY`，启动命令示例如下。

```sh
oce-client-mcp --workspace "$demo/work" --state-dir "$demo/mcp" --initial-sync blocking
```

客户端及其可选的 MCP 依赖由上游发布。测试使用 [oce-client 0.1.0](https://github.com/oce-ai/oce-client/tree/508dfe33cd135a8ad8ed9da290316fcc4b7134d2)。**从 Python OCE 切换时请新建服务目录和客户端状态，全量同步一次。** 旧库及其 checkpoint 不会被直接导入。保留原目录可随时[切回旧服务](docs/operations.md)。

## 使用 Docker

从 [v0.2.0 发布页](https://github.com/lizhian/oce-go/releases/tag/v0.2.0) 下载 `compose.yaml`。可在 Compose 文件旁创建 `.env` 配置模型和密钥。默认端点使用 `host.docker.internal:8994`，需让宿主机上的模型能够接受容器发来的连接。

新实例可直接拉取 AMD64 或 ARM64 镜像。已有实例请先按[升级说明](docs/operations.md#从旧版-oce-go-升级)备份并重建。

```sh
OCE_IMAGE=ghcr.io/lizhian/oce-go:v0.2.0 docker compose up -d --no-build --pull always
```

离线部署可从同一发布页下载对应架构的镜像包。以下以 AMD64 为例，ARM64 请替换文件名中的架构。

```sh
docker load -i oce-go-v0.2.0-docker-linux-amd64.tar.gz
docker compose up -d --no-build --pull never
docker compose logs --tail 20 oce
```

如果未指定 `API_KEY`，可在**自己的终端**从数据卷读取自动生成的密钥。不要将其粘贴到日志、工单或代码库。

```sh
export OCE_API_KEY="$(docker compose exec -T oce sed -n 's/^API_KEY=//p' /home/oce/.oce-go/.env)"
```

源码目录下也可以直接运行 `OCE_IMAGE=oce-go:local docker compose up -d --build`。默认宿主仅发布 `127.0.0.1:8986`，数据保存在命名卷 `oce-data`。详见[容器部署、停机备份与恢复](docs/operations.md)。

## 管理面板

v0.2.0 的原生包和容器镜像均内嵌管理面板。打开 [http://127.0.0.1:8986/ui/](http://127.0.0.1:8986/ui/) 即可管理本机服务，根路径也会跳转到这里。

默认面板源码在 `internal/api/panel/`，由 Go 编译进可执行文件。界面包含概览、左右分栏的八类报表、模型凭据、队列维护和 GC 预览与执行。构建和运行都不依赖外部前端仓库、Node.js、CDN 或在线站点。面板只访问同源服务，登录页默认记住密钥 30 天，点击「退出」或到期后立即清除。建议设置独立的 `ADMIN_API_KEY`，留空时沿用 `API_KEY`。管理操作始终需要鉴权，PocketBase 后台与通用 CRUD 接口保持关闭。若数据目录下存在 `ui/index.html`，该目录会覆盖内嵌面板，移走后重启即可恢复。跨域访问才需配置 `CORS_ORIGINS`。

打开 **设置** 可按分类查看和搜索全部服务参数。修改可编辑项后点击「保存并生效」，新请求立即使用新值，重启后保留。选择「恢复默认」并保存即可重新采用启动配置。详见[配置优先级与只读限制](docs/configuration.md#在管理面板修改设置)。

打开 **工作区索引**，按项目、分支和 worktree 路径筛选，选中工作区即可在右侧查看索引进度，按状态或路径排查文件。原版客户端不上传 Git 信息，可通过「编辑标识」关联已有 checkpoint。页面展示每条链的最新成员，标识过期时会提示确认。详见[工作区索引接口](docs/api.md#工作区索引)。

## 构建和维护

使用 Go 1.27、C 编译器和 Make。在 macOS 或 Linux 上运行以下命令。构建时会下载并校验固定版本的语法包，之后运行无需下载原生依赖。

```sh
make build
make test
make race
./bin/oce-go version
```

Windows 和无 Make 环境请参阅[构建说明](docs/validation.md)。`oce-go optimize` 可在批量同步后停服优化 SQLite 并校验向量。更换模型、维度、分块规则或路径索引开关时，先备份再用 `oce-go reindex` 离线重建。

- [架构与检索流程](docs/architecture.md) 说明文件寻址、工作区边界、后台任务和分批向量搜索。
- [HTTP 接口](docs/api.md) 列出 28 项操作、所需密钥和主要错误。
- [配置表](docs/configuration.md) 列出默认值、热更新及重建条件。
- [运维手册](docs/operations.md) 覆盖迁移、备份、恢复、重建和排错。
- [验收记录](docs/validation.md) 包含原版对照实验、性能数据和复现步骤。[开发计划](DEVELOPMENT_PLAN.md) 保留最初的取舍和验收范围。

## 来源与许可

本项目独立维护，基于 [OpenContextEngine 0.3.1](https://github.com/oce-ai/oce/tree/764c0a7abf8cf321a3ed73b1c0a40a2d99a8a9ea) 移植，采用 [Apache-2.0](LICENSE)。改写范围见 [NOTICE](NOTICE)，再分发组件的许可和声明见 [third_party](third_party/)。
