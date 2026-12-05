"""Check that the screen documents agree and that the brief's button texts are all in the specifications.

Usage (from the repository root): python -I docs/ui/tools/check_docs.py
"""
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from words import problems  # noqa: E402

spec = Path("docs/ui/SCREEN_SPECS.md").read_text(encoding="utf-8")
scen = Path("docs/ui/SCENARIOS.md").read_text(encoding="utf-8")
bad = []

blocks = {m.group(1): m.group(0) for m in re.finditer(r"^## ((?:RP|[DPHSRELU])\d+) .*?(?=^## |\Z)", spec, re.M | re.S)}
# Words on the screen: every quoted line of the specifications, and the result words of the scenario plan.
for sid, block in blocks.items():
    for line in block.splitlines():
        if line.startswith("> "):
            bad += [f"{sid}: {w!r} in {line[2:90]}" for w in problems(line)]
results = scen[scen.index("## 2."):scen.index("## 3.")]
for row in results.splitlines()[4:]:
    if row.startswith("|"):
        bad += [f"results table: {w!r}" for w in problems("|".join(row.split("|")[2:]))]
for row in scen[:scen.index("## 2.")].splitlines():
    if row.startswith("| D"):
        bad += [f"screen list: {w!r} in {row[:60]}" for w in problems("|".join(row.split("|")[3:4]))]

# Every fault is on the same screen in both documents.
for code, screens in re.findall(r"^\| (AAM-[A-Z]+-\d+) \| [^|]+ \| ([^|]+) \|", scen, re.M):
    ids = re.findall(r"\b(?:RP|[DE])\d+\b", screens)
    if ids and not any(f"Fault code {code}" in blocks[i] for i in ids):
        bad.append(f"{code}: scenario plan says {ids}, no full wording there")

# Known and recorded: the program text of DST-15 (CODE_NEEDS C21).
bad = [b for b in bad if not (b.startswith("D18: 'year folder'") and "source layout" in b)]

# Brief section 6 button texts. Left out on purpose: no live trigger (design plan), and removed by personal accounts (C2b).
brief = Path("docs/UI_DESIGN_PROMPT.md").read_text(encoding="utf-8")
section = brief[brief.index("## 6."):brief.index("## 7.")]
skip = {"prompts.go", "docs/UI.md", "Back up this FY folder for 7 more days", "Clear the viewer password"}
for text in re.findall(r"`([^`]+)`", section):
    if text not in skip and text not in spec:
        bad.append(f"brief button not in the specifications: {text}")

print("\n".join(sorted(set(bad))) or "documents agree")
sys.exit(1 if bad else 0)
