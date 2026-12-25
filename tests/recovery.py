"""Crash, rebuild, and GC failure tests in disposable directories."""

from concurrent.futures import ThreadPoolExecutor
from http.server import ThreadingHTTPServer
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import threading
import time
import httpx

import e2e

started = threading.Event()
release = threading.Event()
mode = "blocked"


class Controlled(e2e.Embedding):
    def do_POST(self):
        if mode == "blocked":
            started.set()
            if not release.wait(timeout=30):
                raise TimeoutError("probe not released")
        if mode == "fail":
            self.send_error(400)
            return
        try:
            super().do_POST()
        except (BrokenPipeError, ConnectionResetError):
            pass


def run(base, model):
    global mode
    port = str(e2e.port())
    url = "http://127.0.0.1:" + port
    data = base / "data"
    env = dict(
        os.environ,
        HOST="127.0.0.1",
        PORT=port,
        OCE_API_URL=url,
        API_KEY="recovery-test",
        ADMIN_API_KEY="local-admin",
        EMBED_ENDPOINT=f"http://127.0.0.1:{model.server_port}/v1/embeddings",
        EMBED_MODEL="fixture",
        EMBED_DIMENSIONS="16",
        EMBED_API_KEY="fixture",
        RERANK_ENABLED="false",
        REDIS_URL=os.getenv("OCE_TEST_REDIS_URL", ""),
        LLM_API_KEY="",
        RETRIEVAL_INTENT_PROVIDER_API_KEY="",
        MONITORING_STORE_QUERY_TEXT="false",
        OCE_BENCH_HOT_CONFIG="",
    )
    db = data / "pb_data" / "data.db"

    def post(endpoint, body, status=200):
        token = env["ADMIN_API_KEY" if endpoint.startswith("/admin/") else "API_KEY"]
        res = httpx.post(
            url + endpoint,
            headers={"Authorization": "Bearer " + token},
            json=body,
            timeout=20,
            trust_env=False,
        )
        assert res.status_code == status, (endpoint, res.status_code, res.text[:200])
        return res.json()

    def cli(cmd, options):
        return subprocess.run(
            [e2e.BINARY, cmd, "--data-dir", data],
            env=options,
            text=True,
            capture_output=True,
            timeout=90,
        )

    def wait_ready(names):
        for _ in range(240):
            info = post("/find-missing", {"mem_object_names": names})
            assert not info["unknown_memory_names"]
            if not info["nonindexed_blob_names"]:
                return
            time.sleep(0.1)
        raise TimeoutError("pending jobs not recovered")

    files = [
        {"path": "A/checkout.py", "content": "def calculate_total(x): return x + 3"},
        {"path": "B/checkout.py", "content": "def calculate_total(x): return x + 3"},
    ]
    with e2e.service(data, env) as proc:
        names = post("/batch-upload", {"blobs": files})["blob_names"]
        token = post("/checkpoint-blobs", {"blobs": {"added_blobs": names[:1]}})[
            "new_checkpoint_id"
        ]
        assert started.wait(10)
        post("/admin/queue/reset", {}, 409)
        post("/admin/bench/retrieval-config", {}, 409)
        preview = post("/admin/gc", {"ttl_days": 0, "dry_run": True})
        assert preview["skipped_inflight"] == 2, preview
        proc.kill()
        proc.wait(timeout=10)
        mode = "normal"
        release.set()
    query = {
        "information_request": "calculate_total",
        "blobs": {"checkpoint_id": token},
    }
    with e2e.service(data, env) as proc:
        wait_ready(names)

        def scoped(i):
            content = post(
                "/agents/codebase-retrieval",
                dict(query, blobs={"added_blobs": [names[i % 2]]}),
            )["formatted_retrieval"]
            assert (
                files[i % 2]["path"] in content
                and files[(i + 1) % 2]["path"] not in content
            )

        with ThreadPoolExecutor(8) as pool:
            list(pool.map(scoped, range(32)))
        assert post("/batch-upload", {"blobs": files})["blob_names"] == names
        proc.kill()
        proc.wait(timeout=10)
    print("In-flight crash recovery and concurrent workspace isolation OK")
    with e2e.service(data, env):
        wait_ready(names)
        result = post("/agents/codebase-retrieval", query)
        assert "A/checkout.py" in result["formatted_retrieval"], result
        assert "B/checkout.py" not in result["formatted_retrieval"]
        # A same-dimensional change must also be gated, without tearing down
        # the in-flight runtime or losing working credentials.
        item = post(
            "/admin/credentials",
            {
                "kind": "embed",
                "name": "mismatch",
                "api_key": "fixture",
                "model": "other",
                "endpoint": env["EMBED_ENDPOINT"],
                "dimensions": 16,
            },
            201,
        )
        assert post("/admin/credentials/reload", {})["reloaded"] is False
        assert (
            "A/checkout.py"
            in post("/agents/codebase-retrieval", query)["formatted_retrieval"]
        )
        post(
            "/admin/credentials/" + str(item["id"]) + "/duplicate",
            {"model": "other-2", "status": "disabled"},
            201,
        )
        # Deactivate the test credential after checking the gate.
        res = httpx.patch(
            url + "/admin/credentials/" + str(item["id"]),
            json={"status": "disabled"},
            headers={"Authorization": "Bearer local-admin"},
        )
        res.raise_for_status()
        assert post("/admin/credentials/reload", {})["reloaded"]
    print("Ready-state crash recovery and atomic credential rollback OK")
    with sqlite3.connect(db) as con:
        current = con.execute("select id from generations where active=1").fetchone()
        assert con.execute("select count(*) from sources").fetchone()[0] == 1
        assert con.execute("select count(*) from blob_chunks").fetchone()[0] == 2
        assert not con.execute(
            "select data from metrics where kind='search' and data like '%calculate_total%'"
        ).fetchall()
    mode = "fail"
    failed = cli("reindex", dict(env, EMBED_MODEL="replacement"))
    assert failed.returncode and "HTTP 400" in failed.stderr, failed.stderr
    mode = "normal"
    with sqlite3.connect(db) as con:
        assert (
            con.execute("select id from generations where active=1").fetchone()
            == current
        )
    with e2e.service(data, dict(env, EMBED_MODEL="replacement")):
        post("/agents/codebase-retrieval", query, 503)
        post("/batch-upload", {"blobs": files}, 503)
    with e2e.service(data, env):
        assert (
            "A/checkout.py"
            in post("/agents/codebase-retrieval", query)["formatted_retrieval"]
        )
    print("Failed rebuild, same-dimension mismatch and original checkpoint rollback OK")
    with sqlite3.connect(db) as con:
        con.execute("update blobs set last_seen=0 where name=?", [names[1]])
    with e2e.service(data, env):
        assert post("/admin/gc", {})["deletable_blobs"] == 1
        assert post("/admin/gc", {"dry_run": False})["deleted_blobs"] == 1
        wait_ready(names[:1])
        assert (
            post("/find-missing", {"mem_object_names": names})["unknown_memory_names"]
            == names[1:]
        )
        assert (
            "A/checkout.py"
            in post("/agents/codebase-retrieval", query)["formatted_retrieval"]
        )
    assert cli("doctor", env).returncode == 0
    with sqlite3.connect(db) as con:
        assert con.execute("select count(*) from sources").fetchone()[0] == 1
        assert con.execute("select count(*) from chunks").fetchone()[0] == 1
        con.execute("update sources set body=x'0000'")
    assert cli("reindex", env).returncode != 0
    with sqlite3.connect(db) as con:
        assert (
            con.execute("select id from generations where active=1").fetchone()
            == current
        )
    print("GC reference safety and corrupt-source rebuild refusal OK")


if __name__ == "__main__":
    with (
        tempfile.TemporaryDirectory() as tmp,
        ThreadingHTTPServer(("127.0.0.1", 0), Controlled) as model,
    ):
        threading.Thread(target=model.serve_forever, daemon=True).start()
        try:
            run(Path(tmp), model)
        finally:
            release.set()
            model.shutdown()
