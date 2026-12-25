"""Record scoring and formatting stages from the pinned Python OCE checkout."""

import asyncio
import json
from pathlib import Path

from oce.domain.services.formatter import format_retrieval
from oce.domain.services.intent.taxonomy import QueryIntent
from oce.domain.services.retrieval import RetrievalPipeline
from oce.domain.services.retrieval_strategy import get_strategy
from oce.domain.services.search import SearchHit
from oce.shared.config.settings import RetrievalSettings

pipeline = RetrievalPipeline(
    embedder=None,
    store=None,
    settings=RetrievalSettings(default_top_k=6, max_context_chars=130),
)
tests = [
    ("src/worker.py", 1, 3, "def welcome():\r\n    return '欢迎'\r\n# end\r\n", 0.85),
    ("docs/api.md", 3, 3, "intro", 0.95),
    ("src/worker.py", 3, 5, "line 3\n\nline 5", 0.81),
    ("tests/test_job.py", 9, 9, "assert done", 0.9),
    ("src/worker.py", 2, 3, "duplicate\nlines", 0.8),
    ("src/worker.py", 6, 8, "a\rb\u2028c\n", 0.7),
    ("tools/index.ts", 5, 5, "tool", 0.6),
    ("NOTICE", 4, 4, "notice", 0.3),
    ("README.md", 1, 1, "x" * 140, 0.4),
    ("other.rs", 1, 1, "fn job() {}", 0.34),
]
pool = [
    SearchHit(str(i), p, c, s, str(i), a, b) for i, (p, a, b, c, s) in enumerate(tests)
]
groups = [[0, 1, 5, 3], [1, 0, 2, 6], [3, 7, 2, 0]]
exact = [4, 0, 9]
queries = [
    "  \n",
    "Find file.py",
    "1. Find the cache.\n2) Where is the writer?",
    "授权流程在哪里定义？清理过期记录的任务在哪里？",
    "A valid sentence! a valid sentence! Another one.",
]


def scores(items):
    return [{"id": x.blob_name, "score": x.score} for x in items]


def get(idx):
    return [pool[i] for i in idx]


fused = pipeline._fuse([get(idx) for idx in groups])
data = {
    "pool": [
        {
            "id": h.blob_name,
            "path": h.path,
            "start": h.start_line,
            "end": h.end_line,
            "content": h.content,
            "score": h.score,
        }
        for h in pool
    ],
    "groups": groups,
    "exact": exact,
    "plans": {q: pipeline.query_planner.plan(q) for q in queries},
    "fused": scores(fused),
    "merged": {
        i.value: scores(pipeline._merge_exact_hits("q", get(exact), fused, intent=i))
        for i in (QueryIntent.CALL_CHAIN, QueryIntent.SYMBOL)
    },
    "priority": scores(pipeline._apply_source_priority(pool)),
    "selected": {
        i.value: scores(
            asyncio.run(pipeline._selector_for(get_strategy(i)).select(pool, top_k=10))
        )
        for i in QueryIntent
    },
    "formatted": format_retrieval(get([0, 2, 5])),
}
Path("testdata/upstream/ranking.json").write_text(
    json.dumps(data, indent=2, ensure_ascii=False) + "\n"
)
