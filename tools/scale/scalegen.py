"""Scale-test data generator for AAM Backup v2 (P210). Lab data only; never point it at a real folder.

    python scalegen.py gen   --root E:\\aam_scale\\source --files 434000 --seed 210 [--stop-file F] [--deadline HH:MM]
    python scalegen.py churn --root E:\\aam_scale\\source --seed 211 --pct 1.0 [--stop-file F]
    python scalegen.py count --root E:\\aam_scale\\source

Everything goes into <root>\\FY26-27 (one year folder: one pass per destination, the worst case for one night).
The tree is a CA firm's shape: ~2,200 client folders, each with work-type and month subfolders. File sizes
follow a small-file mix (about 24 GB for 434,000 files): 70% 1-24 KB, 25% 24-150 KB, 4.7% 150-600 KB,
0.3% 1-4 MB, plus one 300 MB mail-store style file. Names include spaces, brackets, '#', '&' and some Malayalam.

Deterministic: the same seed gives the same names and sizes. Content is a slice of a 64 MB random pool with a
unique 32-byte header (file id and version), so no two files are equal. `gen` is resumable: a file already
present with the expected size is kept. `churn` is done once per seed (a marker file in <root>), and changes
about pct% of the files in place (new content, half of them a new size), adds pct/5 % new files, deletes
pct/20 % files and renames 3 client folders (track-renames). Exit code 3 = stopped early (stop file or
deadline); run again to continue.
"""
import argparse
import datetime as dt
import json
import os
import random
import sys
import time

FY = "FY26-27"
POOL_SIZE = 64 * 1024 * 1024
WORK = ["GST", "ITR", "Audit", "TDS", "Bank Statements", "Payroll", "Correspondence", "ROC Filings",
        "Invoices (Sales)", "Invoices (Purchase)", "US Tax 1040", "Ledger & Vouchers"]
MONTHS = ["04 Apr", "05 May", "06 Jun", "07 Jul", "08 Aug", "09 Sep", "10 Oct", "11 Nov"]
EXT = [".pdf", ".xlsx", ".docx", ".xls", ".txt", ".jpg", ".csv", ".xml", ".json", ".doc"]
FIRST = ["Anil", "Biju", "Chacko", "Deepa", "Eldho", "Faisal", "Gopika", "Hari", "Indu", "Jose", "Kiran",
         "Lakshmi", "Manoj", "Nisha", "Omana", "Prakash", "Rajan", "Sreeja", "Thomas", "Unni", "Vinod", "Zainab"]
LAST = ["Traders", "Textiles", "Exports", "Pvt Ltd", "& Sons", "Hospital", "Builders", "Jewellers", "LLP",
        "Agencies", "Motors", "Foods", "Inc (US)", "Trust"]
MAL = ["\u0d15\u0d23\u0d15\u0d4d\u0d15\u0d4d", "\u0d30\u0d38\u0d40\u0d24\u0d4d", "\u0d2c\u0d3f\u0d32\u0d4d\u0d32\u0d4d"]
FILES_PER_CLIENT = 200


def size_for(rng):
    r = rng.random()
    if r < 0.70:
        return rng.randint(1024, 24 * 1024)
    if r < 0.95:
        return rng.randint(24 * 1024, 150 * 1024)
    if r < 0.997:
        return rng.randint(150 * 1024, 600 * 1024)
    return rng.randint(1024 * 1024, 4 * 1024 * 1024)


def plan(files, seed):
    """Yields (relative path, size, mtime) for every file, in a fixed order."""
    rng = random.Random(seed)
    clients = max(1, files // FILES_PER_CLIENT)
    base = dt.datetime(2026, 4, 2, 10, 0, 0).timestamp()
    span = (dt.datetime(2026, 11, 30, 18, 0, 0).timestamp() - base)
    n = 0
    # One mail-store style file that changes every day (Tally/PST pattern).
    yield (os.path.join(FY, "Office", "Mail", "office mail store.pst"), 300 * 1024 * 1024, base + span)
    n += 1
    for c in range(clients):
        name = "C%04d %s %s" % (c, rng.choice(FIRST), rng.choice(LAST))
        if c % 50 == 7:
            name += " " + rng.choice(MAL)
        if c % 97 == 3:
            name += " #%d" % c
        per = files // clients + (1 if c < files % clients else 0)
        for k in range(per):
            if n >= files:
                return
            w = rng.choice(WORK)
            m = rng.choice(MONTHS)
            fn = "%s %s %d%s" % (w.split(" ")[0], m[3:], k, rng.choice(EXT))
            yield (os.path.join(FY, "Clients", name, w, m, fn), size_for(rng), base + rng.random() * span)
            n += 1


class Writer:
    def __init__(self, seed):
        self.pool = random.Random(seed ^ 0x5EED).randbytes(POOL_SIZE)
        self.rng = random.Random(seed ^ 0xC0FFEE)

    def content(self, fid, version, size):
        head = ("AAMSCALE %10d v%04d " % (fid, version)).encode().ljust(32, b".")[:32]
        body = size - len(head)
        if body <= 0:
            return head[:size]
        parts = [head]
        while body > 0:
            off = self.rng.randrange(0, POOL_SIZE - 1)
            take = min(body, POOL_SIZE - off)
            parts.append(self.pool[off:off + take])
            body -= take
        return b"".join(parts)

    def write(self, path, fid, version, size, mtime):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "wb") as f:
            f.write(self.content(fid, version, size))
        os.utime(path, (mtime, mtime))


def stop_now(args):
    if args.stop_file and os.path.exists(args.stop_file):
        return "stop file"
    if args.deadline:
        hh, mm = map(int, args.deadline.split(":"))
        now = dt.datetime.now()
        if (now.hour, now.minute) >= (hh, mm):
            return "deadline " + args.deadline
    return None


def long_path(p):
    p = os.path.abspath(p)
    return p if p.startswith("\\\\?\\") else "\\\\?\\" + p


def cmd_gen(args):
    root = long_path(args.root)
    w = Writer(args.seed)
    t0 = time.time()
    made = kept = 0
    total = 0
    for fid, (rel, size, mtime) in enumerate(plan(args.files, args.seed)):
        p = os.path.join(root, rel)
        total += size
        try:
            if os.path.getsize(p) == size:
                kept += 1
                continue
        except OSError:
            pass
        w.write(p, fid, 0, size, mtime)
        made += 1
        if made % 2000 == 0:
            why = stop_now(args)
            print("gen: %d made, %d kept, %.1f GB planned so far, %.0f s" % (made, kept, total / 1e9, time.time() - t0), flush=True)
            if why:
                print("gen: stopped early (%s)" % why, flush=True)
                return 3
    summary = {"files": args.files, "made": made, "kept": kept, "bytes": total, "seconds": round(time.time() - t0, 1)}
    print("gen: done " + json.dumps(summary), flush=True)
    with open(os.path.join(root, "scalegen_gen.json"), "w") as f:
        json.dump(summary, f)
    return 0


def walk_files(top):
    out = []
    stack = [top]
    while stack:
        d = stack.pop()
        with os.scandir(d) as it:
            for e in it:
                if e.is_dir(follow_symlinks=False):
                    stack.append(e.path)
                elif e.is_file(follow_symlinks=False):
                    out.append(e.path)
    out.sort()
    return out


def cmd_churn(args):
    root = long_path(args.root)
    marker = os.path.join(root, "scalegen_churn_%d.json" % args.seed)
    if os.path.exists(marker):
        print("churn: seed %d already applied (%s)" % (args.seed, marker), flush=True)
        return 0
    t0 = time.time()
    rng = random.Random(args.seed)
    w = Writer(args.seed)
    files = [p for p in walk_files(os.path.join(root, FY)) if not p.endswith(".json")]
    n = len(files)
    n_mod = int(n * args.pct / 100)
    n_add = int(n * args.pct / 500)
    n_del = int(n * args.pct / 2000)
    pick = rng.sample(range(n), n_mod + n_del)
    mod, dele = pick[:n_mod], pick[n_mod:]
    now = time.time()
    mod_bytes = 0
    for i, idx in enumerate(mod):
        p = files[idx]
        size = os.path.getsize(p)
        if rng.random() < 0.5:
            size = max(64, int(size * rng.uniform(0.8, 1.3)))
        w.write(p, 900000000 + idx, args.seed, size, now)
        mod_bytes += size
    # The mail store changes every day.
    pst = os.path.join(root, FY, "Office", "Mail", "office mail store.pst")
    if os.path.exists(pst):
        with open(pst, "r+b") as f:
            for _ in range(20):
                f.seek(rng.randrange(0, 300 * 1024 * 1024 - 65536))
                f.write(rng.randbytes(65536))
        os.utime(pst, (now, now))
    for idx in dele:
        os.remove(files[idx])
    add_bytes = 0
    for k in range(n_add):
        d = os.path.dirname(files[rng.randrange(n)])
        size = size_for(rng)
        w.write(os.path.join(d, "New %d-%d%s" % (args.seed, k, rng.choice(EXT))), 800000000 + k, args.seed, size, now)
        add_bytes += size
    clients_dir = os.path.join(root, FY, "Clients")
    names = sorted(os.listdir(clients_dir))
    renamed = []
    for name in rng.sample(names, min(3, len(names) - 1)):
        new = name + " (renamed %d)" % args.seed
        os.rename(os.path.join(clients_dir, name), os.path.join(clients_dir, new))
        renamed.append([name, new])
    summary = {"seed": args.seed, "pct": args.pct, "files_before": n, "modified": n_mod, "modified_bytes": mod_bytes,
               "added": n_add, "added_bytes": add_bytes, "deleted": n_del, "renamed_folders": renamed,
               "pst_changed": os.path.exists(pst), "seconds": round(time.time() - t0, 1)}
    with open(marker, "w", encoding="utf-8") as f:
        json.dump(summary, f, ensure_ascii=False)
    print("churn: done " + json.dumps(summary, ensure_ascii=True), flush=True)
    return 0


def cmd_count(args):
    root = long_path(args.root)
    t0 = time.time()
    n = b = 0
    for p in walk_files(os.path.join(root, FY)):
        n += 1
        b += os.path.getsize(p)
    print(json.dumps({"files": n, "bytes": b, "seconds": round(time.time() - t0, 1)}), flush=True)
    return 0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("verb", choices=["gen", "churn", "count"])
    ap.add_argument("--root", required=True)
    ap.add_argument("--files", type=int, default=434000)
    ap.add_argument("--seed", type=int, default=210)
    ap.add_argument("--pct", type=float, default=1.0)
    ap.add_argument("--stop-file", default="")
    ap.add_argument("--deadline", default="")
    args = ap.parse_args()
    if "aam_scale" not in args.root.lower():
        print("refused: --root must be inside an aam_scale folder (lab data only)", file=sys.stderr)
        return 2
    return {"gen": cmd_gen, "churn": cmd_churn, "count": cmd_count}[args.verb](args)


if __name__ == "__main__":
    sys.exit(main())
