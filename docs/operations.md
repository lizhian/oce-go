# 部署、迁移与恢复

[开始使用](../README.md) · [配置](configuration.md) · [接口](api.md) · [验证记录](validation.md)

## 日常运行

服务默认监听 `127.0.0.1:8986`。多设备访问时，优先使用受信任的私有网络或有 TLS 的反向代理。不要把承载源码和管理凭据的 HTTP 端口直接公开。每个实例只服务一个可信用户。远程使用时设置独立的 `ADMIN_API_KEY`，并限制防火墙和 CORS 白名单。

| 命令 | 何时用 | 对数据和模型的影响 |
|---|---|---|
| `oce-go init` | 首次配置 | 幂等创建数据目录和随机密钥，不覆盖已有配置 |
| `oce-go serve` | 正常提供服务 | 启动时执行数据库迁移，核对索引，重投待办 |
| `oce-go version` | 核对发行包、提交和平台 | 不打开数据目录 |
| `oce-go doctor` | 停服检查配置、原生库、SQLite、索引和可选 Redis | 打开数据库时应用必要迁移。逐批验证向量归属。嵌入启用时发送固定测试文本，可能产生费用 |
| `oce-go optimize` | 大批量同步结束后停服整理索引 | 执行 SQLite `PRAGMA optimize`，检查向量归属与范数，不调用模型 |
| `oce-go reindex` | 停服重建，适用于模型、维度、切块或索引变化 | 读取保存的文本，重新切块、请求嵌入，构建和校验新一代索引 |

`init`、`serve`、`doctor`、`optimize` 和 `reindex` 使用同一目录锁。使用自定义目录时给每条命令传入相同的 `--data-dir`，外部配置同样传入 `--env-file`。正常退出使用 Ctrl+C 或 SIGTERM。服务停止接收请求，取消在途调用，保留未完成文件状态，刷新指标和索引，然后释放锁。不要用删除锁文件的方法绕过互斥。

### 数据布局

| 相对数据目录 | 内容 | 备份 |
|---|---|---|
| `.env` | 自动生成的服务密钥与本地配置 | 必须保存，另存外部配置和环境变量来源 |
| `pb_data/` | PocketBase、SQLite 主库和附属文件，含原文、凭据、指标、checkpoint、索引代和向量 | 整个目录 |
| `runtime/` | 当前平台的语法动态库缓存 | 可再生 |
| `logs/` | 滚动日志，默认 100 MB，保存 30 天 | 可按需另存 |
| `ui/` | 可选的管理面板覆盖目录，优先于内嵌版本 | 按需保存 |
| `service.lock` | 进程互斥 | 无需备份 |

**保护好整个目录和备份。** gzip 只用于压缩，数据库含完整代码和可被模型调用使用的凭据。默认启用查询文本记录。若不希望保存后续查询，设置 `MONITORING_STORE_QUERY_TEXT=false` 并重启。既有记录仍按保留期清理。更换提供商前要了解哪些代码、查询和路径会送到新端点。

## 从旧版 oce-go 升级

1. 停服并备份**完整旧目录**，包括 `pb_data/`、`vectors/`、`.env` 和外部配置，保留原程序。请在首次运行新版本前完成，打开数据库时会执行迁移并移除废弃的 HNSW 面板覆盖项。
2. 在副本上使用新程序和原模型配置运行 `oce-go reindex --data-dir PATH`。此操作重新嵌入所有保留的文本和已启用的路径，可能产生费用。含文本的旧库若直接启动会提示重建并退出。程序不会自动请求重建，也不会读取或删除旧向量目录。
3. 执行 `oce-go doctor --data-dir PATH` 并启动试验服务，用原 checkpoint 核对命中和排除的文件。保留工作区、凭据和其他设置，无需客户端重新上传。验证成功后再切换。并行测试需要隔离 Redis。
4. 如需回退，停止新程序，用原程序恢复整份停机备份。迁移后不要直接用旧程序打开新库。确认无需回退后，可自行归档或移除旧 `vectors/`。

## 容器

下载 Release 的 `compose.yaml` 和对应架构的容器归档，放入专用空目录，执行 README 中的 `docker load` 和 `docker compose up`。建议用支持可选 `env_file` 的新版 Docker Compose v2。源码构建可用 `docker compose up -d --build`。Compose 的宿主监听端口由 `OCE_PORT` 指定，默认绑定回环地址。镜像名可通过 `OCE_IMAGE` 覆盖。

- 数据目录为 `/home/oce/.oce-go`，命名卷为 `oce-data`，运行身份为 UID/GID 10001。改用 bind mount 时先给该身份读写目录的权限，卷需允许加载共享库。
- 宿主机模型默认通过 `host.docker.internal:8994` 访问。容器里的 `127.0.0.1` 指向容器自身。Linux 上宿主服务如果只绑定回环口，应改用对容器网络开放且受防火墙限制的接口，或直接填写可达的内网地址。
- 配置从宿主的 `.env` 注入时，容器内的自动生成密钥可能被覆盖。客户端要使用实际注入的值。更改宿主环境后执行 `docker compose up -d --force-recreate --no-build --pull never`。
- 临时停机执行 `docker compose stop oce`。维护使用 `docker compose run --rm --no-deps oce doctor`，也可换成 `optimize` 或 `reindex`。完成后执行 `docker compose start oce`。
- 删除容器可执行 `docker compose down`。**不要加 `-v`**，该参数会删除命名卷。迁移 Compose 工作目录时保留项目名或显式指定原数据卷，避免看到一个全新实例。

## 从 Python OCE 切换

1. 记下旧地址、密钥来源、客户端状态目录和启动配置。保留原服务数据库、向量库和客户端数据库。不要让两个服务访问同一目录。
2. 使用 `oce-go init --data-dir "$HOME/.oce-go"` 创建新目录。设置模型端点、维度和密钥，执行 `oce-go doctor`。并行试用时换一个端口，如 `oce-go serve --port 18986`。
3. 在新终端设置 `OCE_API_URL=http://127.0.0.1:18986` 与新 `OCE_API_KEY`。CLI 用 `--state-path` 指向全新的文件，MCP 用 `--state-dir` 指向全新目录。状态文件放在待索引项目之外。每个工作区执行一次全量同步。
4. 核对索引完成情况，用文件名、函数定义和跨文件查询抽检。再进行一次增量修改、重命名和删除，确认旧内容不再命中。管理面板同时更换服务地址和管理密钥。
5. 需要退回时，停止新服务，恢复旧服务及其原地址、密钥和客户端状态，补同步切换期间的工作区变化。首版不导入 Python 版数据库、Milvus 文件或旧令牌。

## 停机备份与异地恢复

先停止服务，确保没有其他进程正在重建或整理。使用仅当前用户可访问的位置。以下命令演示 macOS 和 Linux 原生部署，备份目录应位于数据目录之外。请核对可用空间并另存任何外部配置。

```sh
umask 077
backup="$(mktemp -d "$HOME/oce-backup.XXXXXXXX")"
tar -C "$HOME/.oce-go" --exclude='./runtime' --exclude='./logs' --exclude='./service.lock' \
  -czf "$backup/oce-go.tar.gz" .
tar -tzf "$backup/oce-go.tar.gz" >/dev/null
restore="$(mktemp -d "$HOME/oce-restore.XXXXXXXX")"
tar -xzf "$backup/oce-go.tar.gz" -C "$restore"
REDIS_URL='' ./oce-go doctor --data-dir "$restore"
REDIS_URL='' ./oce-go serve --data-dir "$restore" --port 18986
```

验证时使用原客户端状态的副本和同一 checkpoint，指向试验端口，检查预期文件、行号以及应当排除的路径。若原来通过 `--env-file` 覆盖了配置，恢复时也需要它，并确保演练使用独立 Redis。验证后停止演练实例，保留备份。向量随 SQLite 一起恢复，内存缓存会按需重新填充。

Compose 也可用单独的项目名还原到新卷。下面的归档不含宿主 `.env`，需要单独备份它。命令应在原 Compose 工程目录执行。

```sh
umask 077
backup="$(mktemp -d "$HOME/oce-volume.XXXXXXXX")"
docker compose stop oce
docker compose run --rm -T --no-deps --entrypoint tar oce \
  -C /home/oce/.oce-go --exclude='./runtime' --exclude='./logs' --exclude='./service.lock' \
  -czf - . > "$backup/oce-data.tar.gz"
tar -tzf "$backup/oce-data.tar.gz" >/dev/null
project="oce-restore-$(date +%s)"
docker compose -p "$project" run --rm -T --no-deps --entrypoint tar oce \
  -C /home/oce/.oce-go -xzf - < "$backup/oce-data.tar.gz"
docker compose -p "$project" run --rm --no-deps -e REDIS_URL= oce doctor
docker compose start oce
```

备份恢复后客户端若有更新的数据，重新同步差量。若服务端已经回到更早的 checkpoint 且客户端状态无法对应，为该工作区建立新状态并全量同步。

## 重建与回退

更换嵌入模型、维度、端点、查询指令、输入分段规则、切块参数、持久路径索引开关 时应重建。只改密钥、API 重排、LLM 或缓存容量 不需要重建。数据库中启用的嵌入凭据和 `EMBED_DIMENSIONS` 必须一致。

1. **先备份原配置和完整数据，再更改配置。** 记录原构建版本和模型身份。面板凭据也在 SQLite 中。离线重建会重读所有保留的文本，含已不在当前工作区但尚未被 GC 清理的文件。
2. 停服后运行 `oce-go reindex`。程序报告文本文件数、按历史块数估算的 FP32 字节数和可用空间。该估算还需预留标识符、WAL、暂存批次、SQLite 页面和旧代的空间。按 `向量数量 × 维度 × 4` 估算原始向量大小。100 万条 1024 维内容向量的 FP32 数据约 3.81 GiB。
3. 先核验压缩原文，再发固定模型探针，然后写新代的块、符号和双索引。运行期间服务不可检索。清点并校验每条向量归属和范数，试查成功后才在 SQLite 事务中切换。
4. 执行 `oce-go doctor`，恢复服务并抽样回放原 checkpoint。模型故障或中断会保留旧活动代，恢复旧配置后可启动。成功切换后如需回退，请还原切换前的**整份停机备份**，再同步后续工作区变化。不要只换向量目录或手改数据库指针。
5. 成功和失败的历史代会保留在 SQLite 中，便于诊断和恢复。当前版本没有自动清理旧代或一键回滚命令。做容量或隐私清理时，先验证独立备份。彻底删除需同时考虑旧代、备份、日志和供应商留存。

## 队列和垃圾回收

- 默认两个工作者，受嵌入并发限制。内存队列重启后由 SQLite 重建。Redis 断连恢复后会补投未完成任务。工作者达到失败上限时保留原文，修复模型后可重新上传相同文件或离线重建。路径补写失败也有上限，补写失败不会撤销可用内容。
- `WORKER_ENABLED=false` 停止后台消费者，普通上传改为同步处理。执行队列维护前停止同步客户端，再以此配置重启。`/admin/queue/reset` 的 `sync` 保留有效待办，`purge` 清空队列，两者都可通过 `requeue` 控制是否重新投递。SQLite 的文件数据保留。维护完成后恢复 worker 并重启。
- `POST /admin/gc` 默认只预览，默认 30 天、每次最多 1,000 个过期文件。确认预览、停掉同步客户端并备份后，才可显式传 `dry_run=false`。过期链和文件会被清除。在途和等待中的文件跳过。被其他路径引用的原文会保留。服务不会自动删除备份或迁移前的旧向量目录。

## 常见故障

| 现象 | 检查和处置 |
|---|---|
| `/health` 正常但查不到文件 | 停服执行 `doctor`，确认模型可达、端点支持批量和正确维度。随后看 `/find-missing`、`/admin/queue` 和滚动日志 |
| 客户端提示 `blobs did not become ready` | 固定版本 CLI 默认最多检查 20 次，间隔 0.25 秒。大批量或慢模型可能超时。先等队列处理完成，再用相同的状态路径重新执行 `sync`。超时本身无需删除状态文件 |
| 401 | 分开检查客户端、管理端和模型密钥。部署环境中的 `API_KEY` 可能覆盖文件 |
| 冷启动后数据接口返回 503 | 查看服务器日志以及凭据重载的 `reason`。恢复原嵌入配置或执行停服重建。错误的已保存凭据可通过管理面板禁用再重载 |
| 409 | 检查凭据是否重复、重置队列时 worker 是否仍在运行、评测开关是否已显式开放 |
| `data directory is in use` | 停止使用同一目录的服务或维护进程，等其完整退出 |
| `permission denied`、`failed to map segment` 或原生库加载失败 | 核实系统和 CPU 架构、动态库运行环境、目录权限及挂载选项。使用允许加载共享库的数据卷。不要关闭主机安全机制 |
| SQLite 满、原文损坏或向量清点失败 | 停止写入，先保留现场和备份。释放空间后重试。完整原文可用于重建向量，损坏原文需从可信备份或工作区恢复 |
| 在线面板连不上 | 检查 CORS 来源、协议、浏览器私网访问限制和管理密钥。当前源码构建可直接使用同源 `/ui/` |
