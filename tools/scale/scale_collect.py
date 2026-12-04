"""Collects the scale test's per-step times from the lab program's own records (read only).

    python -I scale_collect.py <lab home> <launcher folder> <out folder> [samples.csv]

Reads <home>\\trace\\*.jsonl (flow trace: S1..S10 start/end edges), <home>\\run_logs\\*\\commands.jsonl (every
rclone call with its step and duration_ms) and the runs table of <home>\\aam.db (opened read only). Writes
<out>\\timings.json and <out>\\timings.md: per launcher step (from <launcher>\\steps.jsonl, which records the
real start and end of each step), the run rows inside it, their S-step durations and their rclone steps.
"""
import glob
import json
import os
import sqlite3
import sys
from datetime import datetime


def ts(s):
    s = s.replace("Z", "+00:00")
    if "." in s:
        head, rest = s.split(".", 1)
        frac = "".join(ch for ch in rest if ch.isdigit())
        tz = rest[len(frac):]
        s = head + "." + frac[:6].ljust(6, "0") + tz
    return datetime.fromisoformat(s)


def load_trace(home):
    spans = []
    open_ = {}
    for path in sorted(glob.glob(os.path.join(home, "trace", "*.jsonl"))):
        with open(path, encoding="utf-8") as f:
            for ln in f:
                try:
                    r = json.loads(ln)
                except ValueError:
                    continue
                part = (r.get("data") or {}).get("part", "") if isinstance(r.get("data"), dict) else ""
                key = (r.get("boot"), r.get("step"), r.get("run", 0), r.get("fy", ""))
                if r.get("edge") == "start":
                    open_.setdefault(key, []).append(r)
                elif r.get("edge") == "end" and open_.get(key):
                    st = open_[key].pop()
                    spans.append({
                        "step": r["step"], "run": r.get("run", 0), "fy": r.get("fy", ""), "target": r.get("target") or st.get("target", ""),
                        "start": st["ts"], "end": r["ts"], "seconds": round((ts(r["ts"]) - ts(st["ts"])).total_seconds(), 2),
                        "outcome": r.get("outcome", ""), "reason": r.get("reason", ""),
                        "part": part or ((st.get("data") or {}).get("part", "") if isinstance(st.get("data"), dict) else ""),
                        "start_data": st.get("data"), "end_data": r.get("data"),
                    })
    return spans


def load_commands(home):
    out = []
    for path in sorted(glob.glob(os.path.join(home, "run_logs", "**", "commands.jsonl"), recursive=True)):
        rundir = os.path.basename(os.path.dirname(path))
        with open(path, encoding="utf-8") as f:
            for ln in f:
                try:
                    r = json.loads(ln)
                except ValueError:
                    continue
                argv = r.get("argv") or []
                out.append({"rundir": rundir, "time": r.get("time"), "step": r.get("step"), "exit": r.get("exit"),
                            "killed": r.get("killed"), "seconds": round((r.get("duration_ms") or 0) / 1000.0, 2),
                            "verb": argv[1] if len(argv) > 1 else ""})
    return out


def load_runs(home):
    db = os.path.join(home, "aam.db")
    if not os.path.exists(db):
        return []
    c = sqlite3.connect("file:" + db.replace("\\", "/") + "?mode=ro", uri=True)
    c.row_factory = sqlite3.Row
    rows = [{k: r[k] for k in r.keys() if r[k] not in (None, "")} for r in c.execute("select * from runs order by id")]
    c.close()
    return rows


def load_steps(launcher):
    p = os.path.join(launcher, "steps.jsonl")
    out = []
    if os.path.exists(p):
        with open(p, encoding="utf-8-sig") as f:
            for ln in f:
                ln = ln.strip()
                if ln:
                    out.append(json.loads(ln))
    return out


def within(t, a, b):
    try:
        x = ts(t).timestamp()
    except Exception:
        return False
    return a <= x <= b


def load_samples(path):
    rows = []
    if path and os.path.exists(path):
        import csv
        with open(path, encoding="ascii", errors="replace") as f:
            for r in csv.DictReader(f):
                try:
                    r["t"] = datetime.strptime(r["time"], "%Y-%m-%d %H:%M:%S").timestamp()
                except ValueError:
                    continue
                rows.append(r)
    return rows


def fnum(x):
    try:
        return float(x)
    except (TypeError, ValueError):
        return 0.0


def sample_summary(rows, a, b):
    """Resource use inside one launcher step: peak memory per process name, CPU seconds used (per pid, last
    minus first sample), mean machine CPU and disk busy."""
    inside = [r for r in rows if a <= r["t"] <= b]
    if not inside:
        return None
    mach = [r for r in inside if r["kind"] == "machine"]
    procs = [r for r in inside if r["kind"] == "proc"]
    out = {"samples": len(mach)}
    if mach:
        out["machine_cpu_pct_mean"] = round(sum(fnum(r["machine_cpu_pct"]) for r in mach) / len(mach), 1)
        out["disk_busy_pct_mean"] = round(sum(min(100.0, fnum(r["disk_busy_pct"])) for r in mach) / len(mach), 1)
    by = {}
    for r in procs:
        by.setdefault(r["name"], {}).setdefault(r["pid"], []).append(r)
    for name, pids in by.items():
        # CPU used inside the step: a process already sampled before the step counts from its first sample in it.
        before = {r["pid"] for r in rows if r["t"] < a and r["kind"] == "proc"}
        cpu = sum(fnum(v[-1]["cpu_s"]) - (fnum(v[0]["cpu_s"]) if pid in before else 0.0) for pid, v in pids.items())
        out[name] = {"processes": len(pids), "cpu_s": round(cpu, 1),
                     "peak_ws_mb": max(fnum(r["ws_mb"]) for v in pids.values() for r in v),
                     "peak_private_mb": max(fnum(r["private_mb"]) for v in pids.values() for r in v),
                     "read_mb": round(sum(fnum(v[-1]["read_mb"]) for v in pids.values()), 0),
                     "write_mb": round(sum(fnum(v[-1]["write_mb"]) for v in pids.values()), 0)}
    return out


def main():
    home, launcher, out = sys.argv[1], sys.argv[2], sys.argv[3]
    samples = load_samples(sys.argv[4] if len(sys.argv) > 4 else "")
    os.makedirs(out, exist_ok=True)
    spans, cmds, runs, steps = load_trace(home), load_commands(home), load_runs(home), load_steps(launcher)
    result = {"steps": [], "runs": runs}
    md = ["# Scale test timings (generated by tools/scale/scale_collect.py)", ""]
    for st in steps:
        if "start" not in st or "end" not in st:
            continue
        a, b = ts(st["start"]).timestamp(), ts(st["end"]).timestamp()
        s_in = [s for s in spans if within(s["start"], a, b)]
        c_in = [c for c in cmds if c.get("time") and within(c["time"], a, b)]
        res = sample_summary(samples, a, b)
        result["steps"].append({"launcher_step": st, "spans": s_in, "commands": c_in, "resources": res})
        md.append("## %s: %.1f min, exit %s" % (st["name"], st.get("minutes", 0), st.get("exit")))
        if st.get("note"):
            md.append("")
            md.append(st["note"])
        if res:
            md += ["", "Resources: " + json.dumps(res)]
        if s_in:
            md += ["", "| S-step | target | fy | part | seconds | outcome | reason |", "|---|---|---|---|---|---|---|"]
            for s in s_in:
                md.append("| %s | %s | %s | %s | %.1f | %s | %s |" % (s["step"], s["target"], s["fy"], s["part"], s["seconds"], s["outcome"], s["reason"]))
        if c_in:
            md += ["", "| rclone step | verb | seconds | exit | killed |", "|---|---|---|---|---|"]
            for c in c_in:
                md.append("| %s | %s | %.1f | %s | %s |" % (c["step"], c["verb"], c["seconds"], c["exit"], c["killed"] or ""))
        md.append("")
    md += ["## Run rows", "", "```"]
    for r in runs:
        md.append(json.dumps(r, default=str))
    md.append("```")
    with open(os.path.join(out, "timings.json"), "w", encoding="utf-8") as f:
        json.dump(result, f, indent=1, default=str)
    with open(os.path.join(out, "timings.md"), "w", encoding="utf-8") as f:
        f.write("\n".join(md) + "\n")
    print("collected: %d spans, %d rclone calls, %d run rows, %d launcher steps" % (len(spans), len(cmds), len(runs), len(steps)))


if __name__ == "__main__":
    main()
