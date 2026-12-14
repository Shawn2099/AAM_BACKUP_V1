# Dashboard page saver and Close presser (runs on the trial box). Password only from env AAM_PW.
# python -I ft_dash_action.py <outdir> <tag> view|close [run ids...]
import html, http.cookiejar, os, re, ssl, sys, urllib.parse, urllib.request
out, tag, action = sys.argv[1], sys.argv[2], sys.argv[3]
runs = sys.argv[4:]
base = "https://127.0.0.1:8443"
ctx = ssl.create_default_context(); ctx.check_hostname = False; ctx.verify_mode = ssl.CERT_NONE
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), urllib.request.HTTPSHandler(context=ctx))
op.open(urllib.request.Request(base + "/login", data=urllib.parse.urlencode({"name": "Admin", "password": os.environ["AAM_PW"], "next": "/status"}).encode()), timeout=60).read()
def get(p):
    return op.open(base + p, timeout=60).read().decode("utf-8", "replace")
def text(h):
    h = re.sub(r"(?s)<(script|style).*?</\1>", "", h); h = re.sub(r"<[^>]+>", "\n", h)
    return "\n".join(l.strip() for l in html.unescape(h).splitlines() if l.strip())
def save(name, h):
    open(os.path.join(out, "%s_%s.html" % (tag, name)), "w", encoding="utf-8").write(h)
    open(os.path.join(out, "%s_%s.txt" % (tag, name)), "w", encoding="utf-8").write(text(h))
st = get("/status"); save("status", st)
keys = re.findall(r'action="/actions/close"[^>]*><input type="hidden" name="key" value="([^"]+)"', st)
print("close keys on /status:", [html.unescape(k) for k in keys])
if action == "close":
    for k in keys:
        r = op.open(urllib.request.Request(base + "/actions/close", data=urllib.parse.urlencode({"key": html.unescape(k)}).encode()), timeout=60)
        print("POST /actions/close", html.unescape(k), "->", r.status, r.geturl()); r.read()
    save("status_after_close", get("/status"))
save("runs", get("/runs"))
for i in runs:
    save("run_%s" % i, get("/runs/%s" % i))
