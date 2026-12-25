"""End-to-end tests with the upstream oce-client (including its MCP tool).

Run with oce-client 508dfe3's Python environment. All state, models and HTTP
listeners are local to this test. Use OCE_BIN to test a release artifact.
"""

import asyncio
import json
import os
import shutil
import socket
import subprocess
import tempfile
import threading
import time
import urllib.request
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

BINARY = Path(os.environ.get("OCE_BIN", "bin/oce-go")).absolute()


class Embedding(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        assert self.path == "/v1/embeddings"
        payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        gate = getattr(self.server, "gate", None)
        if gate is not None and not gate.wait(timeout=45):
            raise TimeoutError("test model held too long")
        items = []
        for index, text in enumerate(payload["input"]):
            vec = [0.0] * payload["dimensions"]
            vec[0] = 1
            vec[1] = 10 if "calculate_total" in text else 0
            vec[2] = 10 if "welcome" in text else 0
            items.append({"index": index, "embedding": vec})
        body = json.dumps(
            {"data": items, "usage": {"total_tokens": len(items)}}
        ).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


@contextmanager
def service(root, env):
    proc = subprocess.Popen(
        [BINARY, "serve", "--data-dir", root, "--port", env["PORT"]], env=env
    )
    try:
        for _ in range(600):
            if proc.poll() is not None:
                raise RuntimeError(f"service exited with {proc.returncode}")
            try:
                with urllib.request.urlopen(
                    env["OCE_API_URL"] + "/health", timeout=1
                ) as res:
                    assert json.load(res) == {"status": "ok"}
                break
            except OSError:
                time.sleep(0.1)
        else:
            raise TimeoutError("service readiness")
        yield proc
    finally:
        proc.terminate()
        proc.wait(timeout=45)


async def mcp(project, state, env):
    from mcp import ClientSession, StdioServerParameters
    from mcp.client.stdio import stdio_client

    params = StdioServerParameters(
        command=shutil.which("oce-client-mcp"),
        args=[
            "--workspace",
            str(project),
            "--api-url",
            env["OCE_API_URL"],
            "--initial-sync",
            "blocking",
            "--state-dir",
            str(state),
        ],
        env=env,
    )
    async with stdio_client(params) as (r, w), ClientSession(r, w) as session:
        await session.initialize()
        result = await session.call_tool(
            "codebase-retrieval", {"information_request": "calculate_total"}
        )
        assert not result.isError and "checkout.py" in str(result.content), result
        print("MCP retrieval OK")


def run(base, model):
    project = base / "workspace"
    project.mkdir()
    checkout = project / "checkout.py"
    checkout.write_text("def calculate_total(amount):\n    return amount * 2\n")
    (project / "other.go").write_text(
        'package greetings\nfunc welcome() string {return "hello"}\n'
    )
    data = base / "data"
    api_port = str(port())
    env = dict(
        os.environ,
        PORT=api_port,
        HOST="127.0.0.1",
        OCE_API_URL="http://127.0.0.1:" + api_port,
        OCE_API_KEY="local-client",
        API_KEY="local-client",
        ADMIN_API_KEY="local-admin",
        EMBED_ENDPOINT=f"http://127.0.0.1:{model.server_port}/v1/embeddings",
        EMBED_MODEL="offline-test",
        EMBED_DIMENSIONS="16",
        EMBED_API_KEY="local-model",
        RERANK_ENABLED="false",
        REDIS_URL=os.getenv("OCE_TEST_REDIS_URL", ""),
        LLM_API_KEY="",
        RETRIEVAL_INTENT_PROVIDER_API_KEY="",
    )

    def cli(*args):
        return subprocess.check_output(
            ["oce-client", "--root", project, "--state-path", base / "state.db", *args],
            env=env,
            text=True,
            stderr=subprocess.STDOUT,
            timeout=60,
        )

    def retrieve():
        return cli(
            "retrieve",
            "Where is " + chr(96) + "calculate_total" + chr(96) + " defined?",
        )

    with service(data, env):
        print(cli("sync", "--json"))
        text = retrieve()
        assert "Path: checkout.py" in text and "amount * 2" in text, text
        print("Initial CLI retrieval OK")
        checkout.write_text("def calculate_total(amount):\n    return amount * 3\n")
        # The stock client has a bounded readiness window. A model slower
        # than that must not cause an incomplete checkpoint to be accepted.
        model.gate = threading.Event()
        try:
            cli("sync")
        except subprocess.CalledProcessError as exc:
            assert "blobs did not become ready" in exc.output, exc.output
        else:
            raise AssertionError("client reported success while the model was blocked")
        finally:
            model.gate.set()
        print("Client detected an unfinished index and can retry")
        cli("sync")
        text = retrieve()
        assert "amount * 3" in text and "amount * 2" not in text, text
        print("Incremental update OK")
        asyncio.run(mcp(project, base / "mcp", env))
        test_lock = subprocess.run(
            [BINARY, "serve", "--data-dir", data],
            check=False,
            env=env,
            capture_output=True,
            timeout=15,
        )
        assert test_lock.returncode and b"in use" in test_lock.stderr
    with service(data, env):
        assert "amount * 3" in retrieve()
        checkout.rename(project / "billing.py")
        cli("sync")
        text = retrieve()
        assert "billing.py" in text and "checkout.py" not in text, text
        (project / "billing.py").unlink()
        cli("sync")
        assert "billing.py" not in retrieve()
        print("Restart, rename and deletion OK")
    env["EMBED_MODEL"] = "offline-test-v2"
    env["EMBED_DIMENSIONS"] = "24"
    for cmd in ("reindex", "optimize", "doctor"):
        subprocess.run(
            [BINARY, cmd, "--data-dir", data], env=env, check=True, timeout=90
        )
    with service(data, env):
        assert "other.go" in cli("retrieve", "welcome")
        print("Reindex with retained checkpoint OK")
    # An offline copy can be restored under a different path. No runtime
    # library or Redis data is needed to recover the original workspace.
    restore = base / "restored service"
    shutil.copytree(
        data, restore, ignore=shutil.ignore_patterns("runtime", "logs", "service.lock")
    )
    subprocess.run(
        [BINARY, "doctor", "--data-dir", restore], env=env, check=True, timeout=90
    )
    with service(restore, env):
        assert "other.go" in cli("retrieve", "welcome")
        assert "billing.py" not in retrieve()
        print("Offline restore into a new directory OK")


if __name__ == "__main__":
    with (
        tempfile.TemporaryDirectory() as tmp,
        ThreadingHTTPServer(("127.0.0.1", 0), Embedding) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            run(Path(tmp), server)
        finally:
            server.shutdown()
