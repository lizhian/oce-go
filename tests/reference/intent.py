"""Run with the upstream OCE checkout and its Python dependencies."""

import ast
import json
import re
from pathlib import Path

from oce.domain.services.intent import patterns as p
from oce.domain.services.intent.resolver import resolve_rules
from oce.domain.services.intent.signals import (
    extract_symbols,
    split_independent_clauses,
)


def camel(k):
    key = "".join(w.title() for w in k.split("_"))
    return key[0].lower() + key[1:] + "RE"


with Path("internal/retrieval/patterns.go").open("w") as out:
    print(
        '// Adapted from OCE 0.3.1 intent/patterns.py. Token boundaries are checked by tokenSpans.\npackage retrieval\nimport "regexp"',
        file=out,
    )
    for k, v in vars(p).items():
        if not isinstance(v, re.Pattern):
            continue
        pat = v.pattern.replace("(?<![A-Za-z0-9_$])", "").replace(
            "(?![A-Za-z0-9_$])", ""
        )
        if v.flags & re.I:
            pat = "(?i)" + pat
        print(
            "var "
            + camel(k)
            + "=regexp.MustCompile("
            + json.dumps(pat, ensure_ascii=False)
            + ")",
            file=out,
        )
    print(
        "var nonSymbols = map[string]bool{"
        + ",".join(json.dumps(k) + ":true" for k in sorted(p.NON_SYMBOL_TERMS))
        + "}",
        file=out,
    )
    print("const fileExtensions = " + json.dumps(p.FILE_EXTENSIONS), file=out)
root = Path(p.__file__).resolve().parents[5]
samples = set()
for file in (
    "test_intent_rules.py",
    "test_intent_consistency.py",
    "test_query_classifier.py",
    "test_query_planner.py",
):
    syntax = ast.parse((root / "tests/unit/domain" / file).read_text())
    for node in ast.walk(syntax):
        if (
            isinstance(node, ast.Constant)
            and isinstance(node.value, str)
            and len(node.value) <= 240
            and not isinstance(getattr(node, "parent", None), ast.Expr)
        ):
            if any(
                k in node.value
                for k in (" ", "?", chr(96), "？", "。", "在哪里", "_", "/", "\n")
            ):
                samples.add(node.value)
with Path("testdata/upstream/intent.json").open("w") as out:
    json.dump(
        [
            dict(
                query=q,
                intent=resolve_rules(q).intent.value,
                symbols=extract_symbols(q),
                parts=split_independent_clauses(q),
            )
            for q in sorted(samples)
        ],
        out,
        ensure_ascii=False,
        indent=2,
    )
