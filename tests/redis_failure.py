"""Stop and restart a dedicated Redis during a job, without restarting Go."""

import json
import os
import socket
import subprocess
import tempfile
import threading
import time
from contextlib import contextmanager
from http.server import ThreadingHTTPServer
from pathlib import Path
from urllib.request import Request, urlopen

import e2e

started = threading.Event()
release = threading.Event()


class Blocked(e2e.Embedding):
    def do_POST(self):
        started.set()
        if not release.wait(30):
            raise TimeoutError("model request not released")
        super().do_POST()


@contextmanager
def redis(root, port):
    p = subprocess.Popen(
        [
            "redis-server",
            "--bind",
            "127.0.0.1",
            "--port",
            str(port),
            "--appendonly",
            "yes",
            "--appendfsync",
            "always",
            "--dir",
            str(root),
        ],
        stdout=subprocess.DEVNULL,
    )
    try:
        for _ in range(100):
            if p.poll() is not None:
                raise RuntimeError("test Redis exited")
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=1) as sock:
                    sock.sendall(b"PING\r\n")
                    if sock.recv(64).startswith(b"+PONG"):
                        break
            except OSError:
                pass
            time.sleep(0.1)
        else:
            raise TimeoutError("Redis startup")
        yield p
    finally:
        if p.poll() is None:
            p.terminate()
            p.wait(timeout=15)


def run(root, model, redis_port):
    api_port = str(e2e.port())
    url = "http://127.0.0.1:" + api_port
    env = dict(
        os.environ,
        HOST="127.0.0.1",
        PORT=api_port,
        OCE_API_URL=url,
        API_KEY="test",
        ADMIN_API_KEY="test",
        EMBED_ENDPOINT=f"http://127.0.0.1:{model.server_port}/v1/embeddings",
        EMBED_DIMENSIONS="16",
        EMBED_API_KEY="fixture",
        RERANK_ENABLED="false",
        REDIS_URL=f"redis://127.0.0.1:{redis_port}/0?dial_timeout=200ms&max_retries=1",
        WORKER_CONCURRENCY="1",
        LLM_API_KEY="",
        RETRIEVAL_INTENT_PROVIDER_API_KEY="",
    )

    def request(path, body=None):
        req = Request(
            url + path,
            data=json.dumps(body).encode() if body else None,
            headers={
                "Authorization": "Bearer test",
                "Content-Type": "application/json",
            },
        )
        with urlopen(req, timeout=30) as res:
            return json.load(res)

    def upload(name):
        return request(
            "/batch-upload",
            {"blobs": [{"path": name, "content": "def welcome(): return 1"}]},
        )["blob_names"]

    with redis(root, redis_port) as cache, e2e.service(root / "service", env) as server:
        names = upload("during.py")
        assert started.wait(10)
        cache.terminate()
        cache.wait(timeout=10)
        release.set()
        # Both the ack of the first job and the Add of the new job now fail.
        names += upload("after.py")
        # Leave Redis offline beyond the first acknowledgment retry.
        time.sleep(2)
        assert request("/find-missing", {"mem_object_names": names})[
            "nonindexed_blob_names"
        ]
        with redis(root, redis_port):
            for _ in range(180):
                assert server.poll() is None
                missing = request("/find-missing", {"mem_object_names": names})
                assert not missing["unknown_memory_names"]
                status = request("/admin/queue")
                if not missing["nonindexed_blob_names"] and not any(
                    status[k] for k in ("main_size", "inflight", "db_pending")
                ):
                    break
                time.sleep(0.1)
            else:
                raise AssertionError((missing, status))
            for name, path in zip(names, ("during.py", "after.py")):
                query = {
                    "blobs": {"added_blobs": [name]},
                    "information_request": "welcome",
                }
                assert (
                    path
                    in request("/agents/codebase-retrieval", query)[
                        "formatted_retrieval"
                    ]
                )
            print(
                "Recovered both jobs and cleared all Redis claims without restarting Go"
            )


if __name__ == "__main__":
    with (
        tempfile.TemporaryDirectory() as tmp,
        ThreadingHTTPServer(("127.0.0.1", 0), Blocked) as model,
    ):
        threading.Thread(target=model.serve_forever, daemon=True).start()
        try:
            run(Path(tmp), model, e2e.port())
        finally:
            release.set()
            model.shutdown()
