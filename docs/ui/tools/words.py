"""One shared list of words that must not be on a screen, and the exact phrases that are allowed."""
import re

BANNED = [
    r"\bsign (in|out)\b", r"\btonight\b", r"\b\d{1,2}(:\d\d)? ?[AP]M\b", r"\bOffice Copy\b", r"\bOnline Copy\b",
    r"\bsync\w*", r"\baudit\w*", r"\bincident\w*", r"\bencrypt\w*", r"\byear folder", r"\bLAN\b", r"\breplica\w*",
    r"\be-mail\b", r"\bretired?\b", r"\bdirectory\b", r"\bensure\b", r"\butilize\b", r"\bvia\b", r"\bunable\b",
    r"\bshould\b", r"\(s\)", r"\b(is|are|am|being) \w+ing\b", r"\bRunning\b", r"\bWaiting\b",
]
# Program name rule: bare "AAM" only in fault codes and commands.
BARE_AAM = r"\bAAM\b(?! Backup|-)"
# Windows names and glossary terms that contain a listed word.
ALLOWED = ["Wake-on-LAN", "Sync now", "Financial-year folder", "financial-year folder", "is missing", "are missing", "aam set-password", "aam set-secret"]


def problems(line):
    for phrase in ALLOWED:
        line = line.replace(phrase, "")
    hits = [m.group(0) for p in BANNED for m in re.finditer(p, line, re.I if p != r"\bLAN\b" else 0)]
    return hits + [m.group(0) for m in re.finditer(BARE_AAM, line)]
