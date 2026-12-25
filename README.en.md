# oce-go

[简体中文](README.md) · [Downloads](https://github.com/lizhian/oce-go/releases/tag/v0.1.0) · [Configuration](docs/configuration.md) · [Validation](docs/validation.md)

oce-go is a self-hosted, single-user Go service for retrieving code across multiple workspaces. It implements the [OCE 0.3.1](https://github.com/oce-ai/oce/tree/764c0a7abf8cf321a3ed73b1c0a40a2d99a8a9ea) HTTP protocol for the original [oce-client](https://github.com/oce-ai/oce-client) and [oce-admin](https://github.com/oce-ai/oce-admin).

The service embeds PocketBase, SQLite, Zvec and Tree-sitter. A local queue schedules work by default. SQLite records pending files across restarts. Configure `REDIS_URL` only if you want Redis. The native server and the container run the same code and need no Python runtime.

**Bring an embedding endpoint.** The distribution includes the vector engine and parsers. Model weights and inference services are separate. Path names, source snippets and queries may be sent to the configured providers. Use trusted endpoints and account for any usage charges.

## Start the server

1. Download the native archive for macOS Apple Silicon, Linux AMD64 or ARM64, or Windows AMD64. Check its SHA-256 digest against `SHA256SUMS`, extract it and open a terminal there.
2. Run `./oce-go init`. On Windows run `.\oce-go.exe init`. It writes a random `API_KEY` into `.oce-go/.env` under your home directory. Keep that key. Edit the file in place. The following example uses an existing local 1024-dimensional model and disables the optional reranker.

```dotenv
EMBED_ENDPOINT=http://127.0.0.1:8994/v1/embeddings
EMBED_MODEL=f2llm-v2-0.6b
EMBED_DIMENSIONS=1024
RERANK_ENABLED=false
```

3. Set `EMBED_API_KEY` if your provider requires it. The embedding endpoint must accept batches of strings, `dimensions` and `encoding_format=float`. With the server stopped, run `./oce-go doctor`. This sends a fixed probe and checks the vector length.
4. Run `./oce-go serve`. In another terminal, `curl http://127.0.0.1:8986/health` should return `{"status":"ok"}`. This is a liveness check. The CLI's `version` command identifies your build. `GET /version` reports the upstream wire version.

For a different data directory, supply the same `--data-dir PATH` to each command. Use one process per directory. Command-line options take precedence over `--env-file`, environment variables, the local `.env` and built-in defaults, in that order. Active database credentials override model settings.

## Retrieve a small workspace

Install [oce-client 0.1.0](https://github.com/oce-ai/oce-client/tree/508dfe33cd135a8ad8ed9da290316fcc4b7134d2) following its own instructions. With the native defaults, run the following in a POSIX shell.

```sh
export OCE_API_URL=http://127.0.0.1:8986
export OCE_API_KEY="$(sed -n 's/^API_KEY=//p' "$HOME/.oce-go/.env")"
demo="$(mktemp -d)"
mkdir "$demo/work"
printf 'def calculate_total(items):\n    return sum(items)\n' > "$demo/work/checkout.py"
oce-client --root "$demo/work" --state-path "$demo/client.db" sync
oce-client --root "$demo/work" --state-path "$demo/client.db" retrieve 'Where is calculate_total defined?'
```

Once indexed, the result should include `Path: checkout.py`, line numbers and the function body. For MCP, install the upstream client's MCP extra, pass the same environment to the host, and use `oce-client-mcp --workspace "$demo/work" --state-dir "$demo/mcp" --initial-sync blocking`.

Give each workspace and server its own client state. When moving from Python OCE, keep the original server directory, URL, keys and client state. Start with a fresh oce-go directory and a fresh `--state-path` or `--state-dir`. Sync everything once. The Python database and old checkpoint IDs cannot be imported. To switch back, restore the original URL, keys and client state together.

## Docker

Download `compose.yaml` and the Linux Docker archive for your architecture from the same release. Place overrides in a private `.env` next to the Compose file. The default model URLs use `host.docker.internal:8994`, so the host model server must be reachable from the container.

```sh
docker load -i oce-go-v0.1.0-docker-linux-amd64.tar.gz
docker compose up -d --no-build --pull never
docker compose logs --tail 20 oce
```

For ARM64 use the `arm64` archive. If no API key was supplied, read the generated one in a private terminal.

```sh
export OCE_API_KEY="$(docker compose exec -T oce sed -n 's/^API_KEY=//p' /home/oce/.oce-go/.env)"
```

You can also build from a checkout with `docker compose up -d --build`. The service runs as UID 10001. Compose publishes port 8986 on the host loopback interface and stores data in a named volume. Keep the volume on a writable filesystem that permits loading shared libraries. Preserve the volume when replacing containers.

## Administration and data protection

Current source builds serve the embedded console at [http://127.0.0.1:8986/ui/](http://127.0.0.1:8986/ui/). The original v0.1.0 release predates the console. Build from this branch with `make build` or `docker build -t oce-go:local .`. The default Chinese-language console is maintained in `internal/api/panel/` and requires no frontend build tools or external sites. It uses the same origin, keeps the key in page memory and supports eight reports, model credentials, queue maintenance and GC with a preview. Set a separate `ADMIN_API_KEY` if possible. When empty it inherits `API_KEY`.

The built-in **工作区索引** view filters checkpoints by project, branch and worktree path. Select a workspace to see its indexing progress and filter files by status or path in the detail pane. The original client omits Git metadata, so use **编辑标识** to label a checkpoint manually. Each chain shows only its latest membership. See the [workspace API](docs/api.md#工作区索引).

For a private build of [oce-admin](https://github.com/oce-ai/oce-admin/tree/1d85ec32d85339bfb01b3f4c753c2c6ac729bf1a), put your checkout in `oce-admin/` and run `make admin` with Node.js and npm. Then run `make build ADMIN=official` or `docker build --build-arg ADMIN=official -t oce-go:admin-local .`. The upstream sources and generated assets are excluded from version control. Check permission before redistribution. Both variants support an operator override in `~/.oce-go/ui/index.html` on restart. PocketBase admin and CRUD routes stay disabled.

Treat everyone holding the API key as a trusted user. A workspace filter isolates retrieval scopes inside the account. For remote access use a trusted network or a TLS reverse proxy. Set `MONITORING_STORE_QUERY_TEXT=false` to suppress query text in future telemetry. The database and backups contain source and credentials.

Stop the service before backup. Copy `.env`, `pb_data/`, `vectors/` and any external configuration together. Restore to a separate directory and verify with `doctor` and an existing checkpoint. Run `optimize` offline after a large sync to compact indexes without model calls. Run `reindex` offline after changing the embedding space, chunking profile or HNSW construction parameters. It calls the model again, builds a separate generation, checks it after reopening and activates it in one SQLite transaction. Keep enough space for both generations. A failed rebuild leaves the previous generation active. Restore its original settings before restarting.

## Build, test and license

Use Go 1.27 and a C compiler. On macOS or Linux run `make build` and `make test`. Without Make, set `CGO_ENABLED=1` and `GOFLAGS=-tags=purego`, run `go run ./tools/prepare` and then `go build -trimpath -o bin/oce-go ./cmd/oce-go`. Add `.exe` on Windows. The build downloads pinned native archives, verifies their digests and embeds the target libraries. The SDK uses deferred loading while Tree-sitter uses CGO.

[API reference](docs/api.md) · [Architecture](docs/architecture.md) · [Operations](docs/operations.md) · [Test results](docs/validation.md). These detailed guides are in Chinese.

This independent port is licensed under [Apache-2.0](LICENSE). See [NOTICE](NOTICE) and [third-party notices](third_party/).
