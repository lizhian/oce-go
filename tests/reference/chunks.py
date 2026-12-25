"""Generate fixed offline expectations with OCE 764c0a7 and grammar pack 1.14.3."""

import json
import os
from tree_sitter_language_pack import PackConfig, configure
from oce.application.factories.chunker import build_chunker
from oce.shared.config.settings import ChunkingSettings
from oce.infrastructure.astchunk.cast_chunker import CastChunker
from oce.domain.chunk.lang import _EXT_TO_LANG
from oce.domain.services.path_document_builder import build_path_document

if os.getenv("GRAMMARS"):
    configure(PackConfig(cache_dir=os.environ["GRAMMARS"]))
chunker = build_chunker(ChunkingSettings())
cases = []
for language in sorted(CastChunker.languages):
    suffix = next(key for key, name in _EXT_TO_LANG.items() if name == language)
    cases.append(
        (
            "src/ExampleService" + suffix if suffix.startswith(".") else suffix,
            "sample = 42\n",
        )
    )
cases += [
    ("src/api/HTTPServer.go", "package api\r\n\r\n// 入口\r\nfunc start() {}\r\n"),
    (
        "x.go",
        "package demo\n\n"
        + "".join(
            'func F%d() {\n    println("%s")\n}\n\n' % (i, "abc" * 180)
            for i in range(8)
        ),
    ),
    (
        "src/functions.py",
        "".join(
            "def hello_%d():\n    # %s\n    return %d\n\n" % (i, "文" * 120, i)
            for i in range(16)
        ),
    ),
    (
        "app.tsx",
        "".join(
            "export function Card%d(){ return <p>%s</p> }\n" % (i, "words " * 75)
            for i in range(4)
        ),
    ),
    (
        "src/read.md",
        "# heading\n\n## title\n"
        + "lorem ipsum " * 70
        + "\n\n## code\n"
        + "sample " * 120,
    ),
    (
        "separate.md",
        "# One\n"
        + "body " * 170
        + "\n\n---\n\n"
        + "next " * 160
        + "\n## Two\n~~~py\n# not a title\nprint(2)\n~~~\n"
        + "after " * 120,
    ),
    (
        "doc.html",
        "<html>\n<body>\n<div>\n"
        + "<span>example</span>\n" * 360
        + "</div>\n</body>\n</html>",
    ),
    (
        "a.jsp",
        "<html>\n<body>\n<% x = 1; %>\n<div>A</div>\n<p>B</p>\n</body>\n</html>\n",
    ),
    (
        "a.vue",
        "<template>\n<div>Hello</div>\n</template>\n<script>const x=1;</script>\n<style>span {color:blue;}</style>",
    ),
    (
        "a.svelte",
        "<script>let x=1</script>\n<p>{x}</p>\n<style>p {color:blue;}</style>",
    ),
    ("unknown.txt", "line1\n\nline2\n" + "generated" * 1000 + "\nmeaningful\n"),
    ("empty.ts", "  \n\n"),
    ("bad.py", "def broken(:\n    x = '文\n"),
]
print(
    json.dumps(
        [
            dict(
                path=path,
                content=src,
                document=build_path_document(path),
                expected=[
                    [c.start_line, c.end_line, c.content_hash]
                    for c in chunker.chunk(src, path)
                ],
            )
            for path, src in cases
        ],
        ensure_ascii=False,
        indent=2,
    )
)
