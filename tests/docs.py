"""Catch stale public instructions before packaging the documentation."""

import json
import re
from pathlib import Path

for file in (
    *Path(".").glob("README*.md"),
    *Path("docs").glob("*.md"),
    Path("DEVELOPMENT_PLAN.md"),
):
    text = file.read_text(encoding="utf-8")
    assert text.count("```") % 2 == 0, file
    for link in re.findall(r"\]\(([^)]+)\)", text):
        if not link.startswith(("http:", "https:", "#")):
            assert (file.parent / link.split("#")[0]).exists(), (file, link)
    for body in re.findall(r"```json\n(.*?)\n```", text, re.DOTALL):
        json.loads(body)

schema = json.loads(Path("testdata/upstream/openapi.json").read_text(encoding="utf-8"))
expected = {
    (method.upper(), path)
    for path, methods in schema["paths"].items()
    for method in methods
}
doc = Path("docs/api.md").read_text(encoding="utf-8")
operations = re.findall(r"^\| A\d\d \| (\w+) \| `([^`]+)`", doc, re.MULTILINE)
assert len(operations) == len(expected) and set(operations) == expected, expected ^ set(
    operations
)
settings = Path("docs/configuration.md").read_text(encoding="utf-8")
documented = set(re.findall(r"^\| `([A-Z_]+)` \|", settings, re.MULTILINE))
sources = [Path("internal/config") / f for f in ("config.go", "settings.go")]
fields = {
    name
    for file in sources
    for name in re.findall(r'env:"([A-Z_]+)"', file.read_text(encoding="utf-8"))
}
assert fields == documented, fields ^ documented
panel = Path("internal/api/panel/settings.js").read_text(encoding="utf-8")
labels = set(re.findall(r"^  ([A-Z_]+): \{", panel, re.MULTILINE))
assert fields == labels, fields ^ labels
editable = {
    name
    for file in sources
    for name in re.findall(r'env:"([A-Z_]+)".*apply:"live"', file.read_text(encoding="utf-8"))
}
panel_fields = set(re.findall(r"^\| `([A-Z_]+)` .*\| 面板", settings, re.MULTILINE))
assert editable == panel_fields, editable ^ panel_fields
print(
    f"Documented {len(expected)} HTTP operations and {len(fields)} environment variables"
)
