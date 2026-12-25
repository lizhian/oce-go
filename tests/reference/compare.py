"""Compare two fresh oce bench runs without publishing source or local paths."""

import hashlib
import json
import os
import sqlite3
from pathlib import Path

work = Path(os.environ["OCE_EVAL_ROOT"]).resolve()
run_id = os.environ["OCE_EVAL_ID"]
reports = work / "runs" / run_id
databases = work / "databases" / run_id
revisions = {
    "flask": "22d924701a6ae2e4cd01e9a15bbaf3946094af65",
    "cc-switch": "40cac1a68edf8c9e7b3a89125cf40bb93a348404",
}


def chunks(repo, implementation):
    go = implementation == "go"
    path = (
        databases / f"{repo}-{implementation}" / ("pb_data/data.db" if go else "oce.db")
    )
    sql = (
        "SELECT b.path,bc.start,bc.end,bc.hash FROM blob_chunks bc JOIN blobs b ON b.id=bc.file_id "
        "WHERE bc.gen=(SELECT id FROM generations WHERE active=1)"
        if go
        else "SELECT b.path,bc.start_line,bc.end_line,bc.content_hash FROM blob_chunks bc "
        "JOIN blobs b ON b.blob_name=bc.blob_name"
    )
    with sqlite3.connect(path.as_uri() + "?mode=ro", uri=True) as db:
        return sorted(db.execute(sql))


def read(repo, implementation):
    (file,) = reports.glob(f"*__{repo}__*__{implementation}.json")
    result = json.loads(file.read_text())
    assert result["repo_commit"] == revisions[repo] and not result["repo_dirty"]
    assert result["skipped"] == 0 and not result["index_reused"]
    rows = sorted(result["per_query"], key=lambda r: r["query_id"])
    assert len(rows) == result["query_count"] == 100
    assert not any(row["error"] for row in rows)
    paths = [(row["query_id"], row["top_paths"]) for row in rows]
    return paths, {
        "files": result["uploaded"],
        "top1": result["top1_total"],
        "mean_ndcg_at_10": result["ndcg_total"] / len(rows),
    }


def digest(values):
    return hashlib.sha256(
        json.dumps(values, ensure_ascii=False, separators=(",", ":")).encode()
    ).hexdigest()


def compare(repo):
    go, python = (chunks(repo, i) for i in ("go", "python"))
    assert go and go == python, (repo, "chunk mismatch", len(go), len(python))
    (a, left), (b, right) = (read(repo, i) for i in ("go", "python"))
    assert left["files"] == right["files"]
    matching = sum(x == y for x, y in zip(a, b, strict=True))
    assert matching == len(a), (repo, matching)
    assert left["mean_ndcg_at_10"] >= right["mean_ndcg_at_10"] - 0.02
    return {
        "commit": revisions[repo],
        "chunks": len(go),
        "chunk_rows_sha256": digest(go),
        "queries": len(a),
        "ordered_path_matches": matching,
        "ordered_paths_sha256": digest(a),
        "go": left,
        "python": right,
    }


if __name__ == "__main__":
    print(json.dumps({repo: compare(repo) for repo in revisions}, indent=2))
