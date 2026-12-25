"""Compare the Go service and OCE with the same local ONNX embeddings.

Requires numpy, tokenizers 0.22.2 and onnxruntime. Run only with the pinned
public benchmarks. The cache contains hashes and vectors, never source texts.
"""

import hashlib
import json
import os
import socket
import sqlite3
import subprocess
import sys
import threading
import time
import urllib.request
from collections import Counter
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import numpy as np
import onnxruntime as ort
from tokenizers import Tokenizer

work = Path(os.environ["OCE_EVAL_ROOT"]).absolute()
work.mkdir(exist_ok=True)
model = work / "model"
run_id = os.getenv("OCE_EVAL_ID", str(os.getpid()))
for filename, expected_hash in {
    "model_quantized.onnx": "66fc00f5f29afcaff34092e1bdd20008ca3918265a82fb9695a551e510cc4ebc",
    "tokenizer.json": "b60b6b43406a48bf3638526314f3d232d97058bc93472ff2de930d43686fa441",
}.items():
    with (model / filename).open("rb") as data:
        if hashlib.file_digest(data, "sha256").hexdigest() != expected_hash:
            raise ValueError(f"unexpected model artifact: {filename}")
ocl = Path(os.environ["OCE_REFERENCE_BIN"]).absolute()
go = Path(os.environ.get("OCE_BIN", "bin/oce-go")).absolute()
tokenizer = Tokenizer.from_file(str(model / "tokenizer.json"))
tokenizer.enable_truncation(max_length=128)
tokenizer.enable_padding(pad_id=1, pad_token="<pad>")
opts = ort.SessionOptions()
opts.intra_op_num_threads = 3
opts.inter_op_num_threads = 1
opts.add_session_config_entry("session.intra_op.allow_spinning", "0")
session = ort.InferenceSession(
    str(model / "model_quantized.onnx"), opts, providers=["CPUExecutionProvider"]
)
cache = sqlite3.connect(work / "vectors.sqlite", check_same_thread=False)
cache.execute("create table if not exists vectors(k text primary key,v blob not null)")
guard = threading.Lock()
stats = Counter()


def embed(texts):
    keys = [hashlib.sha256(t.encode()).hexdigest() for t in texts]
    vectors = {}
    with guard:
        for k in keys:
            row = cache.execute("select v from vectors where k=?", (k,)).fetchone()
            if row:
                vectors[k] = np.frombuffer(row[0], np.float32)
        missing = [(k, t) for k, t in zip(keys, texts) if k not in vectors]
        stats["cache"] += len(keys) - len(missing)
        for i in range(0, len(missing), 16):
            batch = missing[i : i + 16]
            ts = tokenizer.encode_batch([t for _, t in batch])
            ids = np.array([t.ids for t in ts], np.int64)
            mask = np.array([t.attention_mask for t in ts], np.int64)
            x = session.run(
                None,
                {
                    "input_ids": ids,
                    "attention_mask": mask,
                    "token_type_ids": np.zeros_like(ids),
                },
            )[0]
            scores = (x * mask[:, :, None]).sum(axis=1)
            scores /= np.linalg.norm(scores, axis=1, keepdims=True)
            for (k, _), v in zip(batch, scores.astype(np.float32)):
                vectors[k] = v
                cache.execute(
                    "insert or replace into vectors values(?,?)", (k, v.tobytes())
                )
            cache.commit()
            stats["inference"] += len(batch)
        return [vectors[k].tolist() for k in keys]


class EmbedHandler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        if self.path != "/v1/embeddings":
            self.send_error(404)
            return
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert body["dimensions"] == 384
        inputs = body["input"]
        output = json.dumps(
            {
                "object": "list",
                "data": [
                    {"object": "embedding", "index": j, "embedding": v}
                    for j, v in enumerate(embed(inputs))
                ],
                "model": body["model"],
            }
        ).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(output)))
        self.end_headers()
        self.wfile.write(output)


@contextmanager
def server(impl, repo, addr, port):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        api_port = str(sock.getsockname()[1])
    base = "http://127.0.0.1:" + api_port
    root = work / "databases" / run_id / (repo + "-" + impl)
    root.mkdir(parents=True, exist_ok=False)
    (root / ".env").write_text("API_KEY=local-fixture\n")
    env = dict(
        os.environ,
        API_KEY="local-fixture",
        ADMIN_API_KEY="local-admin",
        DB_URL="sqlite+aiosqlite:///" + str(root / "oce.db"),
        MILVUS_ENDPOINT=str(root / "milvus.db"),
        MILVUS_DENSE_DIM="384",
        EMBED_DIMENSIONS="384",
        EMBED_ENDPOINT=f"http://{addr}:{port}/v1/embeddings",
        EMBED_API_KEY="offline",
        EMBED_MODEL="multi-minilm-L12-v2",
        LLM_API_KEY="",
        RETRIEVAL_INTENT_PROVIDER_API_KEY="",
        WORKER_ENABLED="false",
        REDIS_URL="",
        OCE_BENCH_HOT_CONFIG="allow",
        MONITORING_ENABLED="false",
        RETRIEVAL_QUERY_REWRITE_ENABLED="false",
        RERANK_ENABLED="false",
        LLM_RERANK_ENABLED="false",
    )
    log = (work / (repo + "-" + impl + ".log")).open("a")
    proc = subprocess.Popen(
        [go if impl == "go" else ocl, "serve", "--data-dir", root, "--port", api_port],
        env=env,
        stdout=log,
        stderr=log,
    )
    try:
        for _ in range(900):
            if proc.poll() is not None:
                raise RuntimeError("service startup failed")
            try:
                with urllib.request.urlopen(base + "/health", timeout=1) as res:
                    if res.status == 200:
                        break
            except OSError:
                time.sleep(0.1)
        else:
            raise TimeoutError("startup")
        req = urllib.request.Request(
            base + "/admin/credentials/reload",
            data=b"{}",
            headers={
                "Authorization": "Bearer local-admin",
                "Content-Type": "application/json",
            },
        )
        with urllib.request.urlopen(req, timeout=60) as res:
            result = json.load(res)
            assert result["reloaded"], result
        yield base, env
    finally:
        proc.terminate()
        proc.wait(timeout=60)
        log.close()


if __name__ == "__main__":
    with ThreadingHTTPServer(("127.0.0.1", 0), EmbedHandler) as http:
        threading.Thread(target=http.serve_forever, daemon=True).start()
        try:
            for repo in sys.argv[1:] or ("flask", "cc-switch"):
                for impl in os.getenv("OCE_EVAL_IMPL", "go python").split():
                    print("Evaluating", impl, repo, flush=True)
                    with server(impl, repo, *http.server_address) as (url, env):
                        subprocess.run(
                            [
                                ocl,
                                "bench",
                                "run",
                                "--base-url",
                                url,
                                "--repo",
                                repo,
                                "--repo-root",
                                work / repo,
                                "--tag",
                                impl,
                                "--runs-dir",
                                work / "runs" / run_id,
                                "--timeout",
                                "900",
                                "--embedding-timeout",
                                "3600",
                                "--concurrency",
                                "1",
                            ],
                            env=env,
                            check=True,
                        )
                    print("Cache", stats, flush=True)
        finally:
            http.shutdown()
