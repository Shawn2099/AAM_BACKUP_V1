# Generates v2/internal/sim/scenarios/L20_two_year_remote.toml (the L20 two-year lane, ACCEPTANCE.md 6a, P204)
# from one dated calendar, so day numbers are never counted by hand. Run from the repo root:
#   python tools/harness/l20_calendar.py > v2/internal/sim/scenarios/L20_two_year_remote.toml
# Edit the calendar here, never the TOML. Expectations are written per ROW: the row of lab day N holds night N
# and the mails from morning N (07:30) to morning N+1; the TOML's expectation "day" is N+1 (the morning after),
# as aamsim's fillVerdict reads it. Mail labels: fault codes (AAM-NAS-01), RESOLVED:<code>, report:weekly,
# report:monthly (added by the calendar on Mondays and on the 1st, unless "-report:..." removes one), "~X" for a
# mail that may come in this row or the next (sent at the product's next own action), "?" = mail not judged.
# Statuses per destination: "ok" (default), "none", "fail", "any", or a word that must be in a pass status.
import datetime as dt
import re
import sys

START = dt.date(2026, 12, 4)
DAYS = 731


def day(s):
    return (dt.date.fromisoformat(s) - START).days + 1


events = []   # (date, at, actor, event, params, comment)
ops = []      # (date, at, action, params, comment)
rows = {}     # date -> dict(mails=[...], nas=..., cloud=..., note=...)


def ev(date, at, actor, event, params=None, c="", deliberate=False):
    # deliberate: the event's start or end is meant to lie within 2 minutes of a program timer (the timer lint,
    # scenario.TimerClashes, does not report it); the expectation must not depend on which comes first.
    events.append((date, at, actor, event, params or {}, c, deliberate))


def op(date, at, action, params=None, c=""):
    ops.append((date, at, action, params or {}, c))


def row(date, mails=None, nas=None, cloud=None, note=""):
    r = rows.setdefault(date, {"mails": [], "nas": None, "cloud": None, "note": []})
    r["mails"] += mails or []
    if nas:
        r["nas"] = nas
    if cloud:
        r["cloud"] = cloud
    if note:
        r["note"].append(note)


def span(d0, d1):
    a, b = dt.date.fromisoformat(d0), dt.date.fromisoformat(d1)
    while a <= b:
        yield a.isoformat()
        a += dt.timedelta(days=1)


# ======================= Stage 1: lab days 1-14 (2026-12-04 .. 2026-12-17) =======================
row("2026-12-04", note="night 1: first backup of FY26-27 to both destinations (FY25-26 closed, P191); RUN-07 not mailed (P201)")
row("2026-12-05", note="Saturday: the NAS full check night (P208)")
row("2026-12-06", note="Sunday: the cloud full check night (P208)")
ev("2026-12-07", "11:15", "office", "deny_file", {"hours": 20.0, "change": True, "year": "FY26-27"}, "a partner denies read on a changed FY26-27 file (P70)")
row("2026-12-07", note="night 4: both SKIPPED_FILES naming only the denied file; no mail (LCK-01 needs 3 nights)")
ev("2026-12-08", "16:40", "office", "mass_delete", {"files": 40, "year": "FY26-27"}, "whole client folders deleted by mistake, over the limit (SAFE-4)")
ev("2026-12-08", "21:00", "mail", "down", {"hours": 12.0}, "mail server down over the night")
row("2026-12-08", note="night 5: deletions applied, in _versions on the NAS (P46); one DEL-01 per destination, held (mail down)")
row("2026-12-09", mails=["AAM-DEL-01", "AAM-DEL-01"], note="the two held DEL-01 go after 09:00 (SAFE-5), once each")
ev("2026-12-09", "22:00", "server", "power_cut", {"after_step": "S7a", "edge": "start", "target": "nas", "delay_s": 0.0}, "power cut at the NAS transfer start")
row("2026-12-09", note="night 6: Windows recovery restarts the service, sweep abandons the cut run, NAS rerun cleans partials (P202) and is good; RUN-04 held and closed without mail")
ev("2026-12-10", "20:00", "nas", "unreachable", {"hours": 72.0}, "NAS off/cut for 3 nights")
row("2026-12-10", mails=["AAM-NAS-01"], nas="AAM-NAS-01", note="NAS fails (NAS-01, one mail); cloud good")
row("2026-12-11", mails=["~AAM-SYS-03"], nas="AAM-NAS-01", note="morning check names the NAS (one mail, P201); NAS still off: no new mail (P164)")
row("2026-12-12", nas="AAM-NAS-01", note="Saturday NAS check night: NAS still off")
ev("2026-12-13", "15:00", "cloud", "object_changed", {"count": 2, "year": "FY26-27"}, "same-size damage in the bucket stand-in before the Sunday check (L18)")
row("2026-12-13", mails=["RESOLVED:AAM-NAS-01", "~RESOLVED:AAM-SYS-03"], cloud="any",
    note="NAS back at 20:00: catch-up good; cloud check finds and recopies the damage (judge: cloud main matches)")
ev("2026-12-14", "11:00", "office", "bad_name", {"kind": "dot", "year": "FY26-27"}, "a scanner saves a name ending in a dot (P159)")
ev("2026-12-14", "12:00", "clock", "jump", {"by": "+30d"}, "machine clock a month ahead")
ev("2026-12-14", "13:00", "clock", "fix", {}, "clock fixed")
row("2026-12-14", mails=["AAM-CLK-03", "RESOLVED:AAM-CLK-03", "AAM-NAM-01"],
    note="clock pause one critical + resolved (P188); night: SKIPPED_FILES, NAM-01 once for the year folder (P184)")
ev("2026-12-15", "10:00", "office", "bad_name_fix", {}, "the name is fixed")
ev("2026-12-15", "22:50", "nettime", "wrong", {"by": "+1d", "hours": 0.75}, "internet time a day wrong at the schedule")
row("2026-12-15", mails=["RESOLVED:AAM-NAM-01", "AAM-CLK-03", "RESOLVED:AAM-CLK-03"],
    note="runs wait while internet time is wrong, then run; NAM-01 resolved by the next good row")
ev("2026-12-16", "22:00", "server", "internet_down", {"hours": 10.0}, "line down overnight (mail and time server too)")
row("2026-12-16", cloud="AAM-CLD-01", note="NAS good (SMB stays open); cloud fails CLD-01, its mail held (mail server unreachable)")
ev("2026-12-17", "16:00", "office", "tally_overnight", {"lock": "exclusive"}, "Tally left open overnight")
row("2026-12-17", mails=["AAM-CLD-01", "AAM-SYS-03", "RESOLVED:AAM-CLD-01", "~RESOLVED:AAM-SYS-03"],
    note="held CLD-01 and the morning check go after 08:00; night: cloud catch-up good, both resolved")
op("2026-12-11", "09:50", "status", {}, "operator looks at the dashboard during the NAS outage")

# ======================= Stage 2: lab days 15-731 =======================
ev("2026-12-21", "11:00", "office", "rename_client_folder", {"year": "FY26-27"}, "client folder renamed (SC-11, track renames)")
ev("2026-12-22", "15:00", "office", "zip_and_delete", {"year": "FY26-27"}, "folder zipped, original deleted (SC-13)")
ev("2026-12-24", "12:00", "office", "save_outside_year", {"files": 3}, "files saved outside year folders: never backed up, no mail (P16)")
ev("2026-12-26", "15:00", "nas", "damage", {"count": 2}, "same-size damage on the NAS before the Saturday check (L18 #1 NAS)")
row("2026-12-26", nas="any", note="NAS check finds and recopies (judge: NAS main matches)")
ev("2026-12-29", "11:00", "office", "create_year_folder", {"name": "FY 27-28"}, "staff make next year's folder early, other style (P182)")
row("2026-12-31", note="New Year 1, server on: nothing new on 31 December, one year open (P181)")
ev("2027-01-01", "00:00", "nettime", "down", {"hours": 9.0}, "no internet time on 1 January (trusted offline, P188)")
row("2027-01-01", note="FY27-28 active from 1 January: the staff's 'FY 27-28' used, no second folder (P182); two passes per destination")
ev("2027-01-05", "16:30", "office", "mass_delete", {"files": 40, "year": "FY26-27"}, "deletion mistake #2")
row("2027-01-05", mails=["AAM-DEL-01", "AAM-DEL-01"])
ev("2027-01-10", "15:00", "cloud", "object_changed", {"count": 2, "year": "FY26-27"}, "bucket damage #2 before the Sunday check")
row("2027-01-10", cloud="any")
ev("2027-01-17", "20:00", "mail", "login_refused", {"hours": 40.0}, "mail login refused (L05)")
row("2027-01-18", mails=["-report:weekly"], note="weekly report held: mail login refused")
row("2027-01-19", mails=["report:weekly"], note="held weekly report sent once after 12:00")
ev("2027-01-22", "11:00", "office", "deny_folder", {"hours": 20.0, "year": "FY26-27"}, "a client folder cannot be listed (SC-05)")
row("2027-01-22", mails=["?"], nas="any", cloud="any", note="denied folder: copy at the destination untouched (judge); mail not fixed by the docs for one night")
ev("2027-02-01", "10:30", "office", "deny_file", {"hours": 92.0, "change": True, "year": "FY26-27"}, "same file denied 4 nights (L10)")
row("2027-02-03", mails=["AAM-LCK-01"], note="third night: LCK-01 critical")
row("2027-02-05", mails=["RESOLVED:AAM-LCK-01"], note="access back: copied, resolved")
ev("2027-02-09", "22:00", "server", "power_cut", {"after_step": "S6", "edge": "start", "target": "cloud", "delay_s": 0.0}, "power cut #2 at the cloud snapshot step")
op("2027-02-15", "10:00", "verify_now", {"target": "cloud"}, "operator Verify now (L18)")
ev("2027-02-19", "16:00", "office", "tally_overnight", {"lock": "exclusive"})
op("2027-03-01", "10:00", "doctor", {}, "aam doctor")
ev("2027-03-03", "10:00", "server", "off", {"hours": 216.0}, "server off 9 days (L02 9-day outage)")
ev("2027-03-12", "10:00", "server", "on", {}, "server back")
for d in span("2027-03-03", "2027-03-11"):
    row(d, nas="none", cloud="none")
row("2027-03-08", mails=["-report:weekly"], note="server off at the report time")
row("2027-03-12", mails=["?"], note="return: catch-up that night; late report/missed lines not fixed by the docs")
ev("2027-03-23", "20:00", "nas", "unreachable", {"hours": 984.0}, "NAS off 41 nights, across 31 March and 1 May (L03 variant)")
for d in span("2027-03-23", "2027-05-02"):
    row(d, nas="AAM-NAS-01")
row("2027-03-23", mails=["AAM-NAS-01"])
row("2027-03-24", mails=["~AAM-SYS-03"])
row("2027-04-01", note="1 April: final backup of FY26-27 on the cloud, full compare, retired (P13, P84); NAS cannot")
ev("2027-04-12", "22:00", "server", "power_cut", {"after_step": "S7", "edge": "end", "target": "cloud", "delay_s": 0.0}, "power cut #3 after the cloud copy")
for d in span("2027-05-01", "2027-05-12"):
    row(d, mails=["?"], nas="any", note="")
row("2027-05-01", note="1 May: FY26-27 held for the NAS only (FY-01 critical); cloud retired")
row("2027-05-03", note="NAS back 20:00: catch-up, NAS-01 and SYS-03 resolved")
op("2027-05-04", "10:00", "more_days", {"target": "nas", "fy": "FY26-27"}, "operator: 7 more days for the NAS")
ev("2027-05-12", "16:00", "office", "mass_delete", {"files": 40, "year": "FY 27-28"}, "deletion mistake #3")
ev("2027-05-12", "21:00", "mail", "down", {"hours": 48.0}, "mail server down two days")
row("2027-05-14", mails=["AAM-DEL-01", "AAM-DEL-01"], note="held DEL-01 sent once after the mail server is back")
ev("2027-05-20", "12:00", "clock", "back", {"by": "-2d"}, "clock behind the last good time")
ev("2027-05-20", "13:00", "clock", "fix", {})
row("2027-05-20", mails=["AAM-CLK-03", "RESOLVED:AAM-CLK-03"])
ev("2027-06-04", "20:00", "server", "internet_down", {"hours": 59.75}, "internet down for a weekend (L05); back at 07:45 Monday, clear of the 07:00 watchdog check and the 08:00 weekly report (timer lint)")
for d in ["2027-06-04", "2027-06-05", "2027-06-06"]:
    row(d, cloud="AAM-CLD-01")
row("2027-06-07", mails=["AAM-CLD-01", "AAM-SYS-03", "RESOLVED:AAM-CLD-01", "~RESOLVED:AAM-SYS-03"], note="held mails after 07:45; catch-up")
op("2027-06-21", "10:00", "set_schedule", {"target": "nas", "schedule": "manual"}, "NAS manual only (P165)")
for d in span("2027-06-21", "2027-07-04"):
    row(d, nas="none")
op("2027-06-28", "10:30", "run_now", {"target": "nas"}, "operator Run now while manual")
row("2027-06-28", nas="ok")
op("2027-07-05", "10:00", "set_schedule", {"target": "nas", "schedule": "daily 23:00"}, "NAS daily again")
ev("2027-07-14", "23:01", "server", "update_restart", {"pause_min": 3.0}, "update restart inside the window", deliberate=True)
op("2027-08-02", "10:00", "set_budget", {"target": "nas", "hours": 2}, "settings change: budget")
op("2027-08-16", "10:00", "set_budget", {"target": "nas", "hours": 7}, "settings change back")
ev("2027-08-30", "11:00", "office", "rename_year_folder", {"from": "FY 27-28", "to": "FY 27-28 old"}, "year folder renamed for real (P78)")
row("2027-08-30", mails=["AAM-FY-05"], nas="AAM-FY-05", cloud="AAM-FY-05")
row("2027-08-31", mails=["~AAM-SYS-03"], nas="AAM-FY-05", cloud="AAM-FY-05")
ev("2027-09-01", "11:00", "office", "rename_year_folder", {"from": "FY 27-28 old", "to": "FY 27-28"}, "put back")
row("2027-09-01", mails=["RESOLVED:AAM-FY-05", "~RESOLVED:AAM-SYS-03"])
ev("2027-09-13", "11:00", "office", "create_year_folder", {"name": "FY2027-28"}, "two folders for one year (P192)")
row("2027-09-13", mails=["AAM-FY-06"], nas="AAM-FY-06", cloud="AAM-FY-06")
row("2027-09-14", mails=["~AAM-SYS-03"], nas="AAM-FY-06", cloud="AAM-FY-06")
ev("2027-09-15", "11:00", "office", "delete_folder", {"path": "FY2027-28"}, "the extra folder removed")
row("2027-09-15", mails=["RESOLVED:AAM-FY-06", "~RESOLVED:AAM-SYS-03"])
ev("2027-09-25", "15:00", "nas", "damage", {"count": 2}, "NAS damage #2 before the Saturday check")
row("2027-09-25", nas="any")
ev("2027-10-06", "22:00", "server", "power_cut", {"after_step": "S3", "edge": "start", "target": "nas", "delay_s": 0.0}, "power cut #4 at the guard step")
op("2027-10-18", "10:00", "set_schedule", {"target": "nas", "schedule": "off"}, "NAS off: cloud only (P165, P183)")
for d in span("2027-10-18", "2027-10-31"):
    row(d, nas="none")
op("2027-11-01", "10:00", "set_schedule", {"target": "nas", "schedule": "daily 23:00"})
op("2027-11-15", "10:00", "set_schedule", {"target": "cloud", "schedule": "off"}, "cloud off a week")
for d in span("2027-11-15", "2027-11-21"):
    row(d, cloud="none")
op("2027-11-22", "10:00", "set_schedule", {"target": "cloud", "schedule": "daily 23:00"})
ev("2027-11-24", "12:00", "clock", "jump", {"by": "+30d"})
ev("2027-11-24", "13:00", "clock", "fix", {})
row("2027-11-24", mails=["AAM-CLK-03", "RESOLVED:AAM-CLK-03"])
op("2027-12-07", "10:00", "cli_status", {})
ev("2027-12-10", "15:00", "cloud", "object_changed", {"count": 2, "year": "FY 27-28"}, "bucket damage #3 (Sunday check 12 Dec)")
row("2027-12-12", cloud="any")
ev("2027-12-30", "10:00", "server", "off", {"hours": 72.0}, "server off over New Year 2 (FY-10)")
ev("2028-01-02", "10:00", "server", "on", {})
for d in ["2027-12-30", "2027-12-31", "2028-01-01"]:
    row(d, nas="none", cloud="none")
row("2028-01-01", mails=["-report:monthly"])
row("2028-01-02", mails=["?"], note="return: FY28-29 step on return (FY-10), catch-up, late monthly report")
ev("2028-01-12", "16:00", "office", "mass_delete", {"files": 40, "year": "FY 27-28"}, "deletion mistake #4")
row("2028-01-12", mails=["AAM-DEL-01", "AAM-DEL-01"])
ev("2028-01-17", "22:50", "server", "off", {"hours": 7.13}, "server off until 05:58: the night has no budget left (L04)")
ev("2028-01-18", "05:58", "server", "on", {}, deliberate=True)
row("2028-01-17", nas="budget", cloud="budget", note="MISSED budget for both open years; no mail (P201); counts as progress")
ev("2028-02-07", "11:00", "office", "bad_name", {"kind": "space", "year": "FY 27-28"})
row("2028-02-07", mails=["AAM-NAM-01"])
ev("2028-02-09", "10:00", "office", "bad_name_fix", {})
row("2028-02-09", mails=["RESOLVED:AAM-NAM-01"])
ev("2028-02-21", "10:00", "server", "off", {"hours": 72.0}, "server off 3 days (L02)")
ev("2028-02-24", "10:00", "server", "on", {})
for d in ["2028-02-21", "2028-02-22", "2028-02-23"]:
    row(d, nas="none", cloud="none")
row("2028-02-24", mails=["?"])
ev("2028-03-02", "20:00", "server", "internet_down", {"hours": 36.0})
row("2028-03-02", cloud="AAM-CLD-01")
row("2028-03-03", mails=["AAM-CLD-01", "~AAM-SYS-03", "RESOLVED:AAM-CLD-01", "~RESOLVED:AAM-SYS-03"], cloud="any")
ev("2028-03-10", "22:00", "server", "power_cut", {"after_step": "S7a", "edge": "start", "target": "cloud", "delay_s": 0.0}, "power cut #5")
ev("2028-03-30", "10:00", "office", "deny_file", {"hours": 800.0, "change": True, "year": "FY 27-28"}, "a file unreadable all April (L07 held variant)")
row("2028-04-01", mails=["AAM-LCK-01", "AAM-CLK-03", "RESOLVED:AAM-CLK-03"])
ev("2028-04-01", "22:30", "nettime", "wrong", {"by": "+1d", "hours": 1.0}, "internet time wrong on 1 April")
for d in ["2028-04-08", "2028-04-15", "2028-04-22", "2028-04-29"]:
    row(d, mails=["~AAM-LCK-01"], note="7-day reminder of a critical fault (P164)")
for d in span("2028-05-01", "2028-05-04"):
    row(d, mails=["?"], nas="any", cloud="any")
op("2028-05-02", "10:00", "accept_retire", {"target": "nas", "fy": "FY27-28"}, "accept and retire")
op("2028-05-02", "10:05", "accept_retire", {"target": "cloud", "fy": "FY27-28"})
ev("2028-05-20", "15:00", "nas", "damage", {"count": 2}, "NAS damage #3")
row("2028-05-20", nas="any")
ev("2028-06-15", "20:00", "nas", "unreachable", {"hours": 528.0}, "NAS off 3 weeks")
for d in span("2028-06-15", "2028-07-06"):
    row(d, nas="AAM-NAS-01")
row("2028-06-15", mails=["AAM-NAS-01"])
row("2028-06-16", mails=["~AAM-SYS-03"])
row("2028-07-07", mails=["RESOLVED:AAM-NAS-01", "~RESOLVED:AAM-SYS-03"])
ev("2028-09-18", "23:02", "server", "update_restart", {"pause_min": 3.0}, deliberate=True)
ev("2028-09-20", "09:00", "clock", "drift", {"per_day": "+3m"}, "slow drift, under an hour: nothing wrong")
ev("2028-10-08", "09:00", "clock", "fix", {})
ev("2028-10-10", "22:00", "server", "internet_down", {"hours": 10.0})
row("2028-10-10", cloud="AAM-CLD-01")
row("2028-10-11", mails=["AAM-CLD-01", "AAM-SYS-03", "RESOLVED:AAM-CLD-01", "~RESOLVED:AAM-SYS-03"])
ev("2028-10-20", "22:00", "server", "power_cut", {"after_step": "S9", "edge": "start", "target": "cloud", "delay_s": 0.0}, "power cut #6 after the passes")
ev("2028-11-06", "16:00", "office", "mass_delete", {"files": 40, "year": "FY 28-29"})
row("2028-11-06", mails=["AAM-DEL-01", "AAM-DEL-01"])
op("2028-11-20", "10:00", "verify_now", {"target": "nas"})


# ======================= output =======================
def tv(v):
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, (int, float)):
        return repr(v)
    return "'" + v + "'"


def tparams(p):
    return "{ " + ", ".join(f"{k} = {tv(v)}" for k, v in p.items()) + " }"


out = []
w = out.append
header = open(__file__.replace("l20_calendar.py", "l20_header.toml"), encoding="utf-8").read().rstrip() + "\n"
# --lane <short> (e.g. L20b): the same calendar as a fresh lane with its own folders, NAS folder and lab objects, so
# an earlier run's lane root and NAS folder stay untouched as evidence (rerun of stage 1 from day 1, 2026-12-04).
#   python tools/harness/l20_calendar.py --lane L20b > v2/internal/sim/scenarios/L20b_two_year_remote.toml
if "--lane" in sys.argv:
    short = sys.argv[sys.argv.index("--lane") + 1]
    if not re.fullmatch(r"L20[a-z]", short):
        sys.exit(f"--lane {short!r}: expected L20 plus one letter (L20b)")
    for old, new in (('name = "L20_two_year_remote"', f'name = "{short}_two_year_remote"'),
                     ("source_folder = 'aam_sim\\L20\\source'", f"source_folder = 'aam_sim\\{short}\\source'"),
                     ("\\aam_nas\\aam_sim_L20'", f"\\aam_nas\\aam_sim_{short}'")):
        if header.count(old) != 1:
            sys.exit(f"--lane: header line {old!r} not found exactly once")
        header = header.replace(old, new)
    header = header.replace("aam_sim_L20 (the 14-night", f"aam_sim_{short} (the 14-night").replace(
        "Evidence goes to aam_sim_L20_evidence.", f"Evidence goes to aam_sim_{short}_evidence.")
    header = header.replace("# L20 The two-year lane", f"# {short}: a fresh run of the L20 two-year lane", 1)
w(header)
for (date, at, actor, event, params, c, deliberate) in sorted(events, key=lambda e: (e[0], e[1])):
    w("")
    if c:
        w(f"# {date}: {c}")
    w("[[events]]")
    w(f"day = {day(date)}")
    w(f'at = "{at}"')
    w(f'actor = "{actor}"')
    w(f'event = "{event}"')
    if params:
        w(f"params = {tparams(params)}")
    if deliberate:
        w("deliberate = true")
for (date, at, action, params, c) in sorted(ops, key=lambda e: (e[0], e[1])):
    w("")
    if c:
        w(f"# {date}: {c}")
    w("[[operator.actions]]")
    w(f"day = {day(date)}")
    w(f'at = "{at}"')
    w(f'action = "{action}"')
    if params:
        w(f"params = {tparams(params)}")
for date in sorted(rows):
    r = rows[date]
    n = day(date)
    if n < 1 or n > DAYS:
        continue
    w("")
    w(f"# row of lab day {n} ({date}, {dt.date.fromisoformat(date).strftime('%a')})")
    w("[[expectations]]")
    w(f"day = {n + 1}")
    st = {k: r[k] for k in ("nas", "cloud") if r[k]}
    if st:
        w("statuses = " + tparams(st))
    if r["mails"]:
        w("mails = [" + ", ".join('"' + m + '"' for m in r["mails"]) + "]")
    if r["note"]:
        w("note = " + tv("; ".join(r["note"]).replace("'", "")))
print("\n".join(out))

# ======================= not covered by L20, with the reason =======================
# - NAS below its 5 GiB minimum (L13, AAM-DST-11): the NAS is a real share on the dev PC; filling its disk is
#   not allowed (the 14-night trial writes there too). Fallback: proof 6. (disk_fill is stand-in only.)
# - NAS file held open, NAS password change, login clash, refuse shutdown, wake (L10 "where playable", L16):
#   the harness plays only `unreachable` and `damage` on a real share (remoteNASEvent). P162: real NAS later.
# - Snapshot trouble (L11: VSS disabled, competing/foreign snapshot, snapshot lost): needs the source on a lab
#   virtual disk ([lab] source_volume_mb), which a remote-NAS two-year lane does not use; its own cut (G2).
# - Source switched / empty or missing source (L15, SAFE-1): no settings verb for switch_source/accept_volume;
#   deleting the whole source would also end the lane. Fallback: the manual SAFE-1 night (ACCEPTANCE 6a).
# - Restore drill (P138): the harness has no operator restore action yet. Fallback: the RUNBOOK drill by hand.
# - Slow line and a budget run out by data (L04 with data): no lab bandwidth key (slow_line not available)
#   and small data. Played instead: a night whose run can only start at 05:58 (MISSED budget, 2028-01-17).
# - Crash loop, upgrade over a running backup (L14): proofs 15 and 16 (needs a lab crash build/installer).
# - Domain-controller clock role (P188/P209): later, after this lane.
