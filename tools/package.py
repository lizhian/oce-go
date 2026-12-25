"""Assemble the native archive from the exact binary just smoke tested."""

import os
import shutil
import sys
import tempfile
from pathlib import Path

target, version = sys.argv[1:]
name = f"oce-go-{version}-{target}"
binary = Path(os.environ["OCE_BIN"])
Path("dist").mkdir(exist_ok=True)
with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp) / name
    root.mkdir()
    for path in (
        binary,
        Path("LICENSE"),
        Path("NOTICE"),
        Path("DEVELOPMENT_PLAN.md"),
        Path("compose.yaml"),
        *Path(".").glob("README*.md"),
    ):
        shutil.copy2(path, root)
    for folder in ("third_party", "docs"):
        if Path(folder).is_dir():
            shutil.copytree(folder, root / folder)
    if Path(".env.example").exists():
        shutil.copy2(".env.example", root)
    shutil.make_archive(
        "dist/" + name, "zip" if target.startswith("windows") else "gztar", tmp, name
    )
