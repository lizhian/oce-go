"""Exercise the actual native executable or a Docker image with stdlib only."""

import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import uuid
from contextlib import contextmanager
from http.server import ThreadingHTTPServer
from pathlib import Path
from urllib.request import Request, urlopen

from e2e import Embedding, port, service


@contextmanager
def container(image, volume, env):
    name = "oce-smoke-" + uuid.uuid4().hex[:10]
    cmd = [
        "docker",
        "run",
        "--detach",
        "--name",
        name,
        "--network",
        "host",
        "-v",
        volume + ":/home/oce/.oce-go",
    ]
    for key in env:
        cmd.extend(["-e", key])
    subprocess.run(cmd + [image], env=dict(os.environ, **env), check=True)
    try:
        for _ in range(120):
            try:
                with urlopen(env["OCE_API_URL"] + "/health", timeout=1) as res:
                    if res.status == 200:
                        break
            except OSError:
                time.sleep(0.25)
        else:
            subprocess.run(["docker", "logs", name], check=False)
            raise RuntimeError("image did not start")
        yield
    finally:
        subprocess.run(["docker", "stop", name], check=True)
        subprocess.run(["docker", "rm", name], check=True)


def check(root, model, image):
    api_port = str(port())
    base = "http://127.0.0.1:" + api_port
    env = {
        "HOST": "127.0.0.1",
        "PORT": api_port,
        "OCE_API_URL": base,
        "API_KEY": "local-test",
        "ADMIN_API_KEY": "admin-test",
        "EMBED_API_KEY": "model-test",
        "EMBED_DIMENSIONS": "16",
        "EMBED_ENDPOINT": f"http://127.0.0.1:{model.server_port}/v1/embeddings",
        "REDIS_URL": "",
        "RERANK_ENABLED": "false",
        "LLM_API_KEY": "",
        "RETRIEVAL_INTENT_PROVIDER_API_KEY": "",
    }
    volume = "oce-smoke-" + uuid.uuid4().hex

    def serve():
        if image:
            return container(image, volume, env)
        return service(root, dict(os.environ, **env))

    def post(path, payload):
        req = Request(
            base + path,
            data=json.dumps(payload).encode(),
            headers={
                "Content-Type": "application/json",
                "Authorization": "Bearer local-test",
            },
        )
        with urlopen(req, timeout=15) as res:
            return json.load(res)

    try:
        with serve():
            with urlopen(base + "/ui/", timeout=10) as response:
                assert response.status == 200
                assert response.headers.get_content_type() == "text/html"
                assert b"<script" in response.read()
            body = {
                "blobs": [
                    {
                        "path": "amount.py",
                        "content": "def calculate_total(items):\n    return sum(items)\n",
                    }
                ]
            }
            names = post("/batch-upload", body)["blob_names"]
            token = post("/checkpoint-blobs", {"blobs": {"added_blobs": names}})[
                "new_checkpoint_id"
            ]
            for _ in range(100):
                missing = post("/find-missing", {"mem_object_names": names})
                if (
                    not missing["nonindexed_blob_names"]
                    and not missing["unknown_memory_names"]
                ):
                    break
                time.sleep(0.1)
            else:
                raise RuntimeError("file never became ready")
            q = {
                "blobs": {"checkpoint_id": token},
                "information_request": "calculate_total",
            }
            first = post("/agents/codebase-retrieval", q)["formatted_retrieval"]
            assert "Path: amount.py" in first and "return sum(items)" in first, first
        with serve():
            assert post("/agents/codebase-retrieval", q)["formatted_retrieval"] == first
        if image:
            # Run both halves of the documented volume backup using the
            # image's non-root user. The restored volume has no native cache.
            dst = volume + "-restore"
            mount = "/home/oce/.oce-go"
            docker = [
                "docker",
                "run",
                "--rm",
                "--network",
                "none",
                "--entrypoint",
                "tar",
            ]
            backup = subprocess.check_output(
                [
                    *docker,
                    "-v",
                    volume + ":" + mount,
                    image,
                    "-C",
                    mount,
                    "--exclude=./runtime",
                    "--exclude=./logs",
                    "--exclude=./service.lock",
                    "-czf",
                    "-",
                    ".",
                ]
            )
            try:
                subprocess.run(
                    [
                        *docker,
                        "-i",
                        "-v",
                        dst + ":" + mount,
                        image,
                        "-C",
                        mount,
                        "-xzf",
                        "-",
                    ],
                    input=backup,
                    check=True,
                )
                with container(image, dst, env):
                    assert (
                        post("/agents/codebase-retrieval", q)["formatted_retrieval"]
                        == first
                    )
                print("Offline Docker backup and restore to a new volume OK")
            finally:
                subprocess.run(["docker", "volume", "rm", dst], check=True)
        print("Native offline dependencies, sync, retrieval and persistence OK")
    finally:
        if image:
            subprocess.run(["docker", "volume", "rm", volume], check=True)


if __name__ == "__main__":
    with (
        tempfile.TemporaryDirectory() as tmp,
        ThreadingHTTPServer(("127.0.0.1", 0), Embedding) as model,
    ):
        threading.Thread(target=model.serve_forever, daemon=True).start()
        try:
            check(Path(tmp), model, sys.argv[1] if len(sys.argv) > 1 else None)
        finally:
            model.shutdown()
