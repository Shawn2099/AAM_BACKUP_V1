"""Check a downloaded Stitch screen against the wording rules.

Usage: python -I lint_screen.py <screen.html> [--need "Run backup now" ...]
Exit 1 when something is found.
"""
import sys
from html.parser import HTMLParser
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from words import problems  # noqa: E402


class Text(HTMLParser):
    def __init__(self):
        super().__init__()
        self.skip = 0
        self.out = []
        self.scripted = []

    def handle_starttag(self, tag, attrs):
        if tag in ("script", "style"):
            self.skip += 1
        if tag == "script":
            self.scripted.append("script " + (dict(attrs).get("src") or "inline"))
        self.scripted += [k for k, _ in attrs if k.startswith("on")]

    def handle_endtag(self, tag):
        if tag in ("script", "style"):
            self.skip -= 1

    def handle_data(self, data):
        if not self.skip and data.strip():
            self.out.append(" ".join(data.split()))


def main(argv):
    parser = Text()
    parser.feed(open(argv[1], encoding="utf-8").read())
    text = "\n".join(parser.out)
    found = [f"banned word {w!r}: {line}" for line in parser.out for w in problems(line)]
    if "--need" in argv:
        found += [f"missing text: {n}" for n in argv[argv.index("--need") + 1:] if n not in text]
    found += [f"script: {s}" for s in parser.scripted if "tailwindcss" not in s and s != "script inline"]
    if "showToast" in open(argv[1], encoding="utf-8").read():
        found.append("script: showToast")
    print("\n".join(found) or "clean")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
