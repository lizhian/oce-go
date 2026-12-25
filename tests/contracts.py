"""Check all 28 operations against the pinned upstream OpenAPI document.

Use OCE_REFERENCE_BIN for a separate run against the original Python server.
Both processes use disposable databases, keys and a local embedding fixture.
"""

import argparse
import hashlib
import json
import os
import re
import tempfile
import threading
import time
from http.server import ThreadingHTTPServer
from pathlib import Path

import e2e
import httpx
import jsonschema

DOC = json.loads(Path("testdata/upstream/openapi.json").read_text())
EXPECTED = {(m.upper(), p) for p, methods in DOC["paths"].items() for m in methods}
ADMIN = "test-administrator"
USER = "test-client"


def run(base, model, reference):
    port = str(e2e.port())
    url = "http://127.0.0.1:" + port
    env = dict(
        os.environ,
        HOST="127.0.0.1",
        PORT=port,
        API_KEY=USER,
        ADMIN_API_KEY=ADMIN,
        OCE_API_URL=url,
        EMBED_ENDPOINT=f"http://127.0.0.1:{model.server_port}/v1/embeddings",
        EMBED_MODEL="offline-test",
        EMBED_DIMENSIONS="16",
        MILVUS_DENSE_DIM="16",
        EMBED_API_KEY="local-model",
        RERANK_ENABLED="false",
        REDIS_URL="",
        WORKER_ENABLED="false",
        MONITORING_FLUSH_INTERVAL_SECONDS="5" if reference else "0.1",
        LLM_API_KEY="",
        RETRIEVAL_INTENT_PROVIDER_API_KEY="",
        CORS_ORIGINS="http://127.0.0.1:5101",
        OCE_BENCH_HOT_CONFIG="allow",
    )
    root = base / "service"
    root.mkdir()
    if reference:
        e2e.BINARY = Path(os.environ["OCE_REFERENCE_BIN"])
        (root / ".env").write_text("API_KEY=" + USER + "\n")
        env["DB_URL"] = "sqlite+aiosqlite:///" + str(root / "oce.db")
        env["MILVUS_ENDPOINT"] = str(root / "vectors.db")
    covered = set()
    transcript = {}
    client = httpx.Client(base_url=url, timeout=90, trust_env=False)

    def request(m, p, body=None, status=200, key=None, **query):
        if key is None:
            key = ADMIN if p.startswith("/admin/") else USER
        headers = {"Authorization": "Bearer " + key} if key else {}
        res = client.request(m, p, headers=headers, json=body, params=query)
        assert res.status_code == status, (m, p, res.status_code, res.text[:350])
        route = re.sub("/credentials/[0-9]+", "/credentials/{credential_id}", p)
        result = res.json() if res.content else None
        op = m + " " + route
        if status < 300:
            response = DOC["paths"][route][m.lower()]["responses"][str(status)]
            if status == 204:
                assert not res.content
            else:
                schema = {
                    **response["content"]["application/json"]["schema"],
                    "components": DOC["components"],
                }
                jsonschema.Draft202012Validator(schema).validate(result)
            covered.add((m, route))
        transcript.setdefault(op, []).append([status, result])
        return result

    with client, e2e.service(root, env):
        request("GET", "/health", key="")
        request("GET", "/version", key="")
        # Test every protected route before mutating its backing store.
        # A wrong-role token and a missing token must both stop at auth.
        auth_checks = 0
        for method, template in sorted(EXPECTED):
            if template in ("/health", "/version"):
                continue
            path = template.replace("{credential_id}", "98765")
            wrong = USER if path.startswith("/admin/") else ADMIN
            for key in ("", wrong):
                auth = {"Authorization": "Bearer " + key} if key else {}
                res = client.request(method, path, headers=auth, json={})
                assert res.status_code == 401, (method, path, res.status_code)
                assert res.json()["detail"]["error"]["code"] == "invalid_api_key"
                auth_checks += 1
        assert (
            request("GET", "/admin/stats", status=401, key=USER)["detail"]["error"][
                "code"
            ]
            == "invalid_api_key"
        )
        request("POST", "/find-missing", {}, key=ADMIN, status=401)
        request("POST", "/batch-upload", {"blobs": [{"path": ""}]}, status=422)
        preflight = client.options(
            "/admin/stats",
            headers={
                "Origin": env["CORS_ORIGINS"],
                "Access-Control-Request-Method": "GET",
                "Access-Control-Request-Headers": "Authorization",
            },
        )
        assert (
            preflight.status_code == 200
            and preflight.headers["access-control-allow-origin"] == env["CORS_ORIGINS"]
        )
        rejected = client.options(
            "/admin/stats",
            headers={
                "Origin": "https://untrusted.invalid",
                "Access-Control-Request-Method": "GET",
            },
        )
        assert (
            rejected.status_code == 400
            and "access-control-allow-origin" not in rejected.headers
        )
        assert request("POST", "/admin/credentials/reload", {})["reloaded"]
        files = [
            {"path": "a.py", "content": "def calculate_total(x):\n    return x * 2\n"},
            {"path": "b.py", "content": "def welcome():\n    return 'hello'\n"},
        ]
        names = [
            hashlib.sha256((f["path"] + f["content"]).encode()).hexdigest()
            for f in files
        ]
        assert (
            request("POST", "/find-missing", {"mem_object_names": names})[
                "unknown_memory_names"
            ]
            == names
        )
        assert request("POST", "/batch-upload", {"blobs": files})["blob_names"] == names
        status = request(
            "POST",
            "/agents/blob-status",
            {"blobs": {"checkpoint_id": "bad", "added_blobs": names}},
        )
        assert status["checkpoint_not_found"] and not status["nonindexed_blob_names"], (
            status
        )
        token = request(
            "POST", "/checkpoint-blobs", {"blobs": {"added_blobs": names[:1]}}
        )["new_checkpoint_id"]
        assert re.fullmatch("[a-f0-9]{32}:1", token)
        route = "/agents/codebase-retrieval"
        query = {"information_request": "calculate_total"}
        request("POST", route, query, status=400)
        request("POST", route, dict(query, blobs={"checkpoint_id": "bad"}), status=400)
        request(
            "POST",
            route,
            dict(query, blobs={"checkpoint_id": "0" * 32 + ":1"}),
            status=404,
        )
        hits = request("POST", route, dict(query, blobs={"checkpoint_id": token}))
        assert (
            "a.py" in hits["formatted_retrieval"]
            and "b.py" not in hits["formatted_retrieval"]
        ), hits
        empty = request(
            "POST",
            route,
            dict(query, blobs={"checkpoint_id": token, "deleted_blobs": names}),
        )
        assert (
            empty["formatted_retrieval"]
            == "The following code sections were retrieved:"
        )
        fresh = request(
            "POST",
            "/checkpoint-blobs",
            {"blobs": {"checkpoint_id": token, "added_blobs": names[1:]}},
        )
        assert fresh["new_checkpoint_id"] == token[:-1] + "2"
        repeated = request(
            "POST",
            "/batch-upload",
            {
                "blobs": [files[0], files[0]],
                "checkpoint_id": fresh["new_checkpoint_id"],
            },
        )
        assert repeated["blob_names"] == [names[0], names[0]]
        advanced = request(
            "POST",
            "/checkpoint-blobs",
            {"blobs": {"checkpoint_id": token, "deleted_blobs": names[1:]}},
        )
        assert advanced["new_checkpoint_id"] == token[:-1] + "4"
        scoped = request(
            "POST",
            route,
            dict(
                query,
                blobs={
                    "checkpoint_id": token,
                    "deleted_blobs": names[:1],
                    "added_blobs": names[1:],
                },
            ),
        )
        assert (
            "a.py" not in scoped["formatted_retrieval"]
            and "b.py" in scoped["formatted_retrieval"]
        )
        assert request(
            "POST",
            "/agents/blob-status",
            {"blobs": {"checkpoint_id": token, "added_blobs": names + ["unknown"]}},
        )["unknown_blob_names"] == ["unknown"]
        request(
            "POST", "/checkpoint-blobs", {"blobs": {"checkpoint_id": "bad"}}, status=400
        )
        request(
            "POST",
            "/checkpoint-blobs",
            {"blobs": {"checkpoint_id": "0" * 32 + ":1"}},
            status=404,
        )
        assert request("GET", "/admin/credentials") == {"credentials": []}
        first = {
            "kind": "rerank",
            "model": "fixture",
            "api_key": "do-not-echo-this-key-4321",
            "name": "sample",
            "priority": 11,
        }
        created = request("POST", "/admin/credentials", first, 201)
        assert created["api_key_last4"] == "4321" and first[
            "api_key"
        ] not in json.dumps(created)
        request("POST", "/admin/credentials", first, status=409)
        path = "/admin/credentials/" + str(created["id"])
        changed = request("PATCH", path, {"note": "new", "priority": 70})
        assert changed["priority"] == 70 and changed["api_key_last4"] == "4321"
        assert request("PATCH", path, {"note": None})["note"] == "new"
        request("POST", path + "/duplicate", {}, status=409)
        other = request(
            "POST", path + "/duplicate", {"kind": "query_rewrite", "name": "other"}, 201
        )
        assert other["api_key_last4"] == "4321"
        request("DELETE", path, status=204)
        request("DELETE", path, status=404)
        request("DELETE", "/admin/credentials/" + str(other["id"]), status=204)
        assert request("POST", "/admin/credentials/reload", {})["reloaded"]
        request("GET", "/admin/queue")
        request("POST", "/admin/queue/reset", {"mode": "sync"})
        request("POST", "/admin/queue/requeue-stale", {})
        assert request("POST", "/admin/gc", {})["dry_run"]
        bench = "/admin/bench/retrieval-config"
        initial = request("GET", bench)
        tuned = request(
            "POST",
            bench,
            {"retrieval": {"default_top_k": "12"}, "milvus": {"hnsw_ef_search": "72"}},
        )
        assert (
            tuned["effective"]["retrieval"]["default_top_k"] == 12
            and tuned["generation"] == initial["generation"] + 1
        )
        request("POST", bench, {"retrieval": {"secret": 1}}, status=422)
        assert request("GET", bench)["effective"] == tuned["effective"]
        time.sleep(0.5)
        request("GET", "/admin/stats")
        for report in (
            "api-calls",
            "retrieval",
            "retrieval/slow-queries",
            "retrieval/empty-queries",
            "tokens",
            "index-inventory",
            "resources",
            "storage",
        ):
            result = request("GET", "/admin/reports/" + report)
            if report == "index-inventory":
                assert (
                    result["blob_total"] == 2
                    and result["chain_total"] == 1
                    and result["chunk_total"] == 2
                ), result
        request("GET", "/admin/reports/api-calls", status=422, bucket="year")
        assert covered == EXPECTED, EXPECTED - covered
    print(
        f"OK: {len(covered)}/{len(EXPECTED)} operations, {sum(map(len, transcript.values()))} recorded requests, {auth_checks} auth checks, 2 CORS checks"
    )
    return transcript


def normalized(transcript):
    # Live telemetry and storage are asserted independently. All other
    # responses are compared with the reference, including error payloads.
    def stable(v):
        if isinstance(v, dict):
            return {
                k: stable(val)
                for k, val in v.items()
                if k
                not in (
                    "codebase_retrieval_elapsed_ms",
                    "created_at",
                    "updated_at",
                    "last_used_at",
                )
            }
        if isinstance(v, list):
            return [stable(x) for x in v]
        if isinstance(v, str):
            return re.sub("[0-9a-f]{32}:", "CHAIN:", v)
        return v

    return {
        k: stable(v)
        for k, v in transcript.items()
        if not k.startswith(("GET /admin/stats", "GET /admin/reports/"))
        or k == "GET /admin/reports/index-inventory"
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--reference", action="store_true")
    parser.add_argument("--output", type=Path)
    parser.add_argument("--normalized", type=Path)
    args = parser.parse_args()
    with (
        tempfile.TemporaryDirectory() as tmp,
        ThreadingHTTPServer(("127.0.0.1", 0), e2e.Embedding) as model,
    ):
        threading.Thread(target=model.serve_forever, daemon=True).start()
        try:
            transcript = run(Path(tmp), model, args.reference)
            if args.normalized:
                args.normalized.write_text(
                    json.dumps(
                        normalized(transcript),
                        ensure_ascii=False,
                        indent=2,
                        sort_keys=True,
                    )
                    + "\n"
                )
            if not args.reference:
                expected = json.loads(
                    Path("testdata/upstream/contract.json").read_text()
                )
                assert normalized(transcript) == expected, [
                    k for k, v in expected.items() if normalized(transcript).get(k) != v
                ]
            if args.output:
                args.output.write_text(
                    json.dumps(transcript, ensure_ascii=False, indent=2)
                )
        finally:
            model.shutdown()
