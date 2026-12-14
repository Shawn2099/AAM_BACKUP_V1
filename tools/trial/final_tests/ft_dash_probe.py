# Dashboard responsiveness probe (runs on the trial box; Python's TLS can talk to the dashboard, PowerShell 5.1 on
# Server 2016 cannot). Logs in as Admin (password from the environment variable AAM_PW, never printed or written),
# then every <interval> s times GET /health, /status and /runs until the stop file appears or <seconds> pass.
# Usage: python -I ft_dash_probe.py <out.csv> <seconds> <interval> <stopfile>
import http.cookiejar, os, ssl, sys, time, urllib.parse, urllib.request

out, seconds, interval, stop = sys.argv[1], float(sys.argv[2]), float(sys.argv[3]), sys.argv[4]
base = "https://127.0.0.1:8443"
ctx = ssl.create_default_context(); ctx.check_hostname = False; ctx.verify_mode = ssl.CERT_NONE
cj = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cj), urllib.request.HTTPSHandler(context=ctx))

def get(path):
    t = time.time()
    try:
        with op.open(base + path, timeout=60) as r:
            body = r.read(); code = r.status; final = r.geturl()
    except Exception as e:  # noqa: BLE001
        return time.time() - t, "ERR " + type(e).__name__, 0, ""
    return time.time() - t, code, len(body), final

with open(out, "w", encoding="utf-8") as f:
    f.write("time,path,seconds,code,bytes,final\n")
    data = urllib.parse.urlencode({"name": "Admin", "password": os.environ["AAM_PW"], "next": "/status"}).encode()
    t = time.time()
    try:
        with op.open(urllib.request.Request(base + "/login", data=data), timeout=60) as r:
            f.write("%s,POST /login,%.3f,%s,%d,%s\n" % (time.strftime("%H:%M:%S"), time.time() - t, r.status, len(r.read()), r.geturl()))
    except Exception as e:  # noqa: BLE001
        f.write("%s,POST /login,%.3f,ERR %s,0,\n" % (time.strftime("%H:%M:%S"), time.time() - t, type(e).__name__))
    f.flush()
    end = time.time() + seconds
    while time.time() < end and not os.path.exists(stop):
        for p in ("/health", "/status", "/runs"):
            s, c, n, fin = get(p)
            f.write("%s,%s,%.3f,%s,%d,%s\n" % (time.strftime("%H:%M:%S"), p, s, c, n, fin)); f.flush()
        time.sleep(interval)
