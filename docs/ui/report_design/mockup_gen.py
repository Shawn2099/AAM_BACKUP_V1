# Generates static A4 mockups (HTML, mm units) of the AAM Backup report redesign.
CSS = """
*{box-sizing:border-box;margin:0;padding:0}
body{background:#fff;font-family:Helvetica,Arial,sans-serif;color:#1c2733;font-size:9pt;line-height:1.3}
.page{position:relative;width:210mm;height:297mm;overflow:hidden;background:#fff}
.hdr{position:absolute;left:0;top:0;width:210mm;height:27mm;background:#1b4f8f;color:#fff}
.hdr .logo{position:absolute;left:12mm;top:7mm}
.hdr .t{position:absolute;left:25mm;top:7.5mm;font-size:17pt;font-weight:bold}
.hdr .s{position:absolute;left:25mm;top:16mm;font-size:10.5pt;color:#d6e4f5}
.hdr .r{position:absolute;right:12mm;top:8mm;text-align:right;font-size:8.5pt;color:#d6e4f5;line-height:1.5}
.hdr .r b{color:#fff;font-size:10pt}
.abs{position:absolute}
.verdict{position:absolute;left:12mm;width:186mm;border-radius:3mm;padding:4mm 5mm 4mm 17mm}
.v-warn{background:#fff1cc;color:#7a3b00;border:.3mm solid #e8c566;border-left:2.2mm solid #7a3b00}
.v-ok{background:#e4f4ec;color:#0b6b3f;border:.3mm solid #9fd3b7;border-left:2.2mm solid #0b6b3f}
.verdict .ic{position:absolute;left:5mm;top:4.5mm}
.verdict h1{font-size:15pt;line-height:1.1}
.verdict p{font-size:10pt;margin-top:1mm;font-weight:bold}
.verdict ul{margin-top:1.5mm;list-style:none;font-size:8.8pt;font-weight:normal}
.verdict li{padding-left:3.5mm;position:relative}
.verdict li:before{content:"";position:absolute;left:0;top:1.6mm;width:1.4mm;height:1.4mm;background:currentColor;border-radius:50%}
.kpi{position:absolute;width:43.5mm;height:23mm;border:.3mm solid #d5dde8;border-radius:3mm;padding:3mm 3.5mm;background:#f7f9fc}
.kpi .l{font-size:7.5pt;color:#4a5a6e}
.kpi .v{font-size:15pt;font-weight:bold;color:#1b4f8f;margin-top:.8mm;line-height:1.1}
.kpi .v small{font-size:8.5pt;font-weight:normal;color:#4a5a6e}
.kpi .n{font-size:7.5pt;color:#4a5a6e;margin-top:.8mm}
.h2{position:absolute;left:12mm;font-size:11.5pt;font-weight:bold;color:#1b4f8f;border-bottom:.3mm solid #d5dde8;width:186mm;padding-bottom:1mm}
.card{position:absolute;border:.3mm solid #cfd8e4;border-radius:3mm;background:#fff;overflow:hidden}
.card .ch{height:9mm;background:#eef3f9;border-bottom:.3mm solid #cfd8e4;padding:2.4mm 4mm;font-weight:bold;font-size:11pt;color:#1b4f8f}
.chip{position:absolute;right:3mm;top:2mm;border-radius:3mm;padding:.7mm 2.4mm;font-size:7.5pt;font-weight:bold}
.c-ok{background:#e4f4ec;color:#0b6b3f}.c-warn{background:#fff1cc;color:#7a3b00}.c-err{background:#fdecea;color:#b3261e}.c-off{background:#eceff3;color:#4a5a6e}
.row{display:flex;justify-content:space-between;padding:0 4mm;font-size:8.5pt;line-height:5.2mm}
.row .k{color:#4a5a6e}.row .v{font-weight:bold;text-align:right}
.strip{display:flex;gap:1.2mm;padding:0 4mm}
.cell{width:10.5mm;height:11mm;border-radius:1.6mm;text-align:center;font-size:6.5pt;font-weight:bold;padding-top:.8mm;position:relative}
.cell svg{display:block;margin:.3mm auto 0}
.s-ok{background:#e4f4ec;color:#0b6b3f;border:.25mm solid #9fd3b7}
.s-sk{background:#fff1cc;color:#7a3b00;border:.25mm solid #e8c566}
.s-ms{background:#fdecea;color:#b3261e;border:.25mm solid #eba59f}
.s-na{background:#f1f3f6;color:#8a97a6;border:.25mm dashed #c5cdd8}
table.t{position:absolute;left:12mm;width:186mm;border-collapse:collapse;font-size:8.3pt}
table.t th{background:#eef3f9;color:#1b4f8f;text-align:left;padding:1.6mm 2.2mm;border-bottom:.3mm solid #cfd8e4;font-size:8pt}
table.t td{padding:1.7mm 2.2mm;border-bottom:.2mm solid #e3e8ef;vertical-align:top}
table.t tr:nth-child(even) td{background:#fafbfd}
.pill{display:inline-block;border-radius:3mm;padding:.4mm 2mm;font-size:7.5pt;font-weight:bold}
.ftr{position:absolute;left:12mm;bottom:8mm;width:186mm;border-top:.3mm solid #d5dde8;padding-top:2mm;font-size:7.5pt;color:#4a5a6e;display:flex;justify-content:space-between}
.prob{position:absolute;left:12mm;width:186mm;border:.3mm solid #eba59f;border-left:2.2mm solid #b3261e;border-radius:2.5mm;background:#fdecea;padding:2.5mm 4mm;font-size:8.6pt}
.prob b{color:#b3261e}
.off{position:absolute;left:12mm;width:186mm;border:.3mm dashed #aab4c2;border-radius:2.5mm;background:#f1f3f6;padding:2.2mm 4mm;font-size:8.4pt;color:#4a5a6e}
.tag{position:absolute;right:3mm;top:-2.6mm;background:#fff;border:.2mm solid #aab4c2;font-size:6pt;padding:0 1.4mm;border-radius:1mm;color:#6a7686}
.legend{position:absolute;left:12mm;display:flex;gap:5mm;font-size:7.5pt;color:#4a5a6e;align-items:center}
.legend span{display:inline-flex;align-items:center;gap:1.2mm}
.lg{width:4mm;height:4mm;border-radius:1mm;display:inline-block}
"""
SYMS = """<svg width="0" height="0" style="position:absolute"><defs>
<symbol id="tick" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="none" stroke="currentColor" stroke-width="2.2"/><polyline points="7,12.5 10.5,16 17,8.5" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></symbol>
<symbol id="warn" viewBox="0 0 24 24"><polygon points="12,3 22,20 2,20" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round"/><line x1="12" y1="9.5" x2="12" y2="14.5" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"/><circle cx="12" cy="17.2" r="1.3" fill="currentColor"/></symbol>
<symbol id="miss" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="none" stroke="currentColor" stroke-width="2.2"/><line x1="8" y1="8" x2="16" y2="16" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"/><line x1="16" y1="8" x2="8" y2="16" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"/></symbol>
<symbol id="dash" viewBox="0 0 24 24"><line x1="7" y1="12" x2="17" y2="12" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"/></symbol>
<symbol id="shield" viewBox="0 0 24 24"><path d="M12 2 L21 5.5 V12 C21 17 17 20.5 12 22 C7 20.5 3 17 3 12 V5.5 Z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><polyline points="8,12 11,15 16.5,9" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></symbol>
</defs></svg>"""
def ic(n,s=4):return f'<svg width="{s}mm" height="{s}mm"><use href="#{n}"/></svg>'
def hdr(title,sub,right2):
    return f'''<div class="hdr"><div class="logo" style="color:#fff">{ic("shield",10)}</div><div class="t">{title}</div><div class="s">{sub}</div>
<div class="r"><b>Sharma &amp; Co., Chartered Accountants</b><br>{right2}</div></div>'''
def ftr(n,tot,extra="Last check 12 Dec 2026"):
    return f'<div class="ftr"><span>Sharma &amp; Co., Chartered Accountants &nbsp;|&nbsp; mainserver &nbsp;|&nbsp; AAM Backup 2.1.1 &nbsp;|&nbsp; {extra}</span><span>Page {n} of {tot}</span></div>'
def kpi(x,y,l,v,n,ico=""):
    return f'<div class="kpi" style="left:{x}mm;top:{y}mm"><div class="l">{l}</div><div class="v">{v}</div><div class="n">{n}</div></div>'
def cell(state,top,bot=""):
    cls={"ok":"s-ok","sk":"s-sk","ms":"s-ms","na":"s-na"}[state]
    i={"ok":"tick","sk":"warn","ms":"miss","na":"dash"}[state]
    return f'<div class="cell {cls}">{top}{ic(i,4.6)}</div>'
def page(body,w=210):
    return f'<!DOCTYPE html><html><head><meta charset="utf-8"><style>{CSS}</style></head><body>{SYMS}<div class="page">{body}</div></body></html>'
def tr(cells):return "<tr>"+"".join(f"<td>{c}</td>" for c in cells)+"</tr>"
def th(cells):return "<tr>"+"".join(f"<th>{c}</th>" for c in cells)+"</tr>"
def stat(state,text):
    cls={"ok":"c-ok","sk":"c-warn","ms":"c-err","err":"c-err","na":"c-off"}[state]
    i={"ok":"tick","sk":"warn","ms":"miss","err":"miss","na":"dash"}[state]
    return f'<span class="pill {cls}" style="display:inline-flex;gap:1mm;align-items:center">{ic(i,3.2)}{text}</span>'

DAYS="MTWTFSS"
def week_strip(states):
    return '<div class="strip">'+"".join(cell(s,DAYS[i]) for i,s in enumerate(states))+'</div>'
def dest_card(x,y,name,chip_cls,chip,states,good,lastgood,check,files,w=91,h=64):
    return f'''<div class="card" style="left:{x}mm;top:{y}mm;width:{w}mm;height:{h}mm"><div class="ch">{name}<span class="chip {chip_cls}" style="display:inline-flex;gap:1mm;align-items:center">{ic("warn" if chip_cls=="c-warn" else "tick",3.2)}{chip}</span></div>
<div style="height:3mm"></div><div class="abs" style="left:4mm;top:12mm;font-size:7.5pt;color:#4a5a6e">Nights, 7 Dec to 13 Dec</div><div style="height:4mm"></div>{week_strip(states)}
<div style="height:3.2mm"></div>
<div class="row"><span class="k">Good nights</span><span class="v">{good}</span></div>
<div class="row"><span class="k">Last good backup</span><span class="v">{lastgood}</span></div>
<div class="row"><span class="k">Weekly check</span><span class="v">{check}</span></div>
<div class="row"><span class="k">Files protected</span><span class="v">{files}</span></div></div>'''

LEG=lambda y:f'''<div class="legend" style="top:{y}mm"><span><i class="lg s-ok" style="color:#0b6b3f">{ic("tick",3.4)}</i>Safe</span><span><i class="lg s-sk" style="color:#7a3b00">{ic("warn",3.4)}</i>Some Files Skipped</span><span><i class="lg s-ms" style="color:#b3261e">{ic("miss",3.4)}</i>Did Not Run</span><span><i class="lg s-na" style="color:#8a97a6">{ic("dash",3.4)}</i>No Night Due</span></div>'''

# ---------- weekly p1
w1 = hdr("AAM Backup Weekly Report","7 Dec to 13 Dec 2026","Made 14 Dec 2026 08:00 on mainserver")
w1 += f'''<div class="verdict v-warn" style="top:33mm;height:37mm"><div class="ic">{ic("warn",9)}</div><h1>Needs Attention</h1><p>3 problems need your attention.</p>
<ul><li>Cloud: 1 of 7 nights was not good</li><li>A warning is open: NAS-03 (some files were in use)</li><li>2 backups need attention in this period</li></ul></div>'''
w1 += kpi(12,75,"Good nights","13 <small>of 14</small>","NAS 7 of 7, Cloud 6 of 7")
w1 += kpi(59.5,75,"Data protected","36.8 <small>GB</small>","About 18,510 files, FY26-27")
w1 += kpi(107,75,"Last good backup","13 Dec <small>01:00</small>","NAS")
w1 += kpi(154.5,75,"Email","None <small>failed</small>","2 sent in this period")
w1 += '<div class="h2" style="top:103mm">Destinations</div>'
w1 += dest_card(12,110,"NAS","c-warn","Needs Attention",["ok","ok","ok","sk","ok","ok","ok"],"7 of 7","13 Dec 2026 01:00",'FY26-27 Passed<br><span style="font-weight:normal;color:#4a5a6e;font-size:7.5pt">12 Dec 2026 18:00</span>',"FY26-27: 18,510 (36.8 GB)")
w1 += dest_card(107,110,"Cloud","c-warn","Needs Attention",["ok","ok","ok","ok","ok","ms","ok"],"6 of 7","12 Dec 2026 01:00",'FY26-27 Passed<br><span style="font-weight:normal;color:#4a5a6e;font-size:7.5pt">12 Dec 2026 19:00</span>',"FY26-27: 18,495 (36.8 GB)")
w1 += LEG(178)
w1 += '<div class="h2" style="top:187mm">Open Problems</div>'
w1 += f'''<div class="prob" style="top:195mm"><div style="display:flex;gap:2.5mm"><span style="color:#b3261e">{ic("warn",5)}</span><div><b>You must decide on this in the dashboard</b><br>Some files were in use, and AAM Backup skipped them (NAS-03). NAS, FY26-27, open since 10 Dec 2026.</div></div></div>'''
w1 += '<div class="h2" style="top:218mm">Turned Off</div>'
w1 += '<div class="off" style="top:226mm"><span class="tag">Example. Appears only when a destination is off</span>The cloud is turned off since 1 Dec 2026. AAM Backup does not make backups or checks.</div>'
w1 += '<div class="h2" style="top:241mm">Email</div><div class="abs" style="left:12mm;top:249mm;font-size:8.8pt">No email failed in this period. 2 emails sent. <span style="color:#4a5a6e">Full run list: attached CSV.</span></div>'
w1 += ftr(1,2)
open("weekly_p1.html","w",encoding="utf8").write(page(w1))

# ---------- weekly p2
w2 = hdr("AAM Backup Weekly Report","7 Dec to 13 Dec 2026","Details")
w2 += '<div class="h2" style="top:33mm">Backups And Weekly Checks That Need Attention</div>'
w2 += '<table class="t" style="top:41mm">'+th(["Date","Destination","Status","Problem"])+tr(["10 Dec 2026","NAS, FY26-27",stat("sk","Some Files Skipped (2 files)"),"Some files were in use (NAS-03)"])+tr(["12 Dec 2026","Cloud, FY26-27",stat("ms","Did Not Run (1 time)"),"The night was missed. The cloud has no backup for this night."])+'</table>'
w2 += '<div class="h2" style="top:70mm">Night By Night</div>'
# grid: rows per destination, 7 cols with date
def grid(top,rows,dates,labels):
    h='<div class="abs" style="left:12mm;top:%dmm;width:186mm">'%top
    h+='<div style="display:flex;margin-left:26mm;gap:1.5mm">'+"".join(f'<div style="width:19.8mm;text-align:center;font-size:7.5pt;color:#4a5a6e">{d}</div>' for d in dates)+'</div>'
    for name,sts in rows:
        h+=f'<div style="display:flex;align-items:center;margin-top:1.5mm"><div style="width:26mm;font-weight:bold;font-size:9pt">{name}</div><div style="display:flex;gap:1.5mm">'
        for s,t in sts:
            cls={"ok":"s-ok","sk":"s-sk","ms":"s-ms","na":"s-na"}[s];i={"ok":"tick","sk":"warn","ms":"miss","na":"dash"}[s]
            col={"ok":"#0b6b3f","sk":"#7a3b00","ms":"#b3261e","na":"#8a97a6"}[s]
            h+=f'<div class="{cls}" style="width:19.8mm;height:12mm;border-radius:1.8mm;text-align:center;padding-top:1mm;color:{col}">{ic(i,4.6)}<div style="font-size:6.3pt;font-weight:bold;line-height:1.1">{t}</div></div>'
        h+='</div></div>'
    return h+'</div>'
dts=["Mon 7 Dec","Tue 8 Dec","Wed 9 Dec","Thu 10 Dec","Fri 11 Dec","Sat 12 Dec","Sun 13 Dec"]
w2 += grid(78,[("NAS",[("ok","Safe"),("ok","Safe"),("ok","Safe"),("sk","2 files skipped"),("ok","Safe"),("ok","Safe"),("ok","Safe")]),("Cloud",[("ok","Safe")]*5+[("ms","Did not run"),("ok","Safe")])],dts,0)
w2 += LEG(110)
w2 += '<div class="h2" style="top:121mm">Timeline</div>'
rows=[("Mon 7 Dec 2026","ok","Completed","ok","Completed"),("Tue 8 Dec 2026","ok","Completed","ok","Completed"),("Wed 9 Dec 2026","ok","Completed","ok","Completed"),("Thu 10 Dec 2026","sk","Completed. AAM Backup skipped 2 files","ok","Completed"),("Fri 11 Dec 2026","ok","Completed","ok","Completed"),("Sat 12 Dec 2026","ok","Completed","ms","Did not run (1 time)"),("Sun 13 Dec 2026","ok","Completed","ok","Completed")]
w2 += '<table class="t" style="top:129mm">'+th(["Date","NAS","Cloud"])+"".join(tr([d,stat(a,b),stat(c,e)]) for d,a,b,c,e in rows)+'</table>'
w2 += '<div class="h2" style="top:197mm">Who Did What</div>'
w2 += '<table class="t" style="top:205mm">'+th(["Date And Time","Person","Action"])+tr(["9 Dec 2026 10:00","Anita","Pressed Run Backup Now for the NAS"])+tr(["11 Dec 2026 11:00","Rajesh","Pressed Verify Now for the cloud"])+'</table>'
w2 += '<div class="h2" style="top:232mm">Weekly Checks</div>'
w2 += '<table class="t" style="top:240mm">'+th(["Destination","Year","Result","When"])+tr(["NAS","FY26-27",stat("ok","Passed"),"12 Dec 2026 18:00"])+tr(["Cloud","FY26-27",stat("ok","Passed"),"12 Dec 2026 19:00"])+'</table>'
w2 += ftr(2,2)
open("weekly_p2.html","w",encoding="utf8").write(page(w2))

# ---------- monthly p1
import datetime
d0=datetime.date(2026,11,1)
def heat(top,name,special,sumtxt):
    h=f'<div class="abs" style="left:12mm;top:{top}mm;width:186mm"><div style="display:flex;justify-content:space-between;align-items:baseline;margin-bottom:1.2mm"><b style="font-size:10pt;color:#1b4f8f">{name}</b><span style="font-size:8pt;color:#4a5a6e">{sumtxt}</span></div><div style="display:flex;gap:.7mm">'
    for i in range(30):
        d=d0+datetime.timedelta(days=i)
        s=special.get(i+1,"ok")
        cls={"ok":"s-ok","sk":"s-sk","ms":"s-ms"}[s];ico={"ok":"tick","sk":"warn","ms":"miss"}[s]
        col={"ok":"#0b6b3f","sk":"#7a3b00","ms":"#b3261e"}[s]
        mon = d.weekday()==0
        h+=f'<div class="{cls}" style="width:5.95mm;height:12mm;border-radius:1mm;text-align:center;color:{col};padding-top:.6mm;{"margin-left:1mm;" if mon else ""}"><div style="font-size:5.6pt;font-weight:bold">{d.day}</div>{ic(ico,3.6)}<div style="font-size:5pt;color:#4a5a6e;font-weight:normal">{"MTWTFSS"[d.weekday()]}</div></div>'
    return h+'</div></div>'
m1 = hdr("AAM Backup Monthly Report","November 2026","Made 1 Dec 2026 08:00 on mainserver")
m1 += f'''<div class="verdict v-warn" style="top:33mm;height:37mm"><div class="ic">{ic("warn",9)}</div><h1>Needs Attention</h1><p>3 problems need your attention.</p>
<ul><li>Cloud: 1 of 30 nights was not good</li><li>A warning is open: NAS-03 (some files were in use)</li><li>2 backups need attention in this period</li></ul></div>'''
m1 += kpi(12,75,"Good nights","59 <small>of 60</small>","NAS 30 of 30, Cloud 29 of 30")
m1 += kpi(59.5,75,"Data protected","36.8 <small>GB</small>","About 18,510 files, FY26-27")
m1 += kpi(107,75,"Last good backup","30 Nov <small>01:00</small>","NAS")
m1 += kpi(154.5,75,"Email","None <small>failed</small>","9 sent in this period")
m1 += '<div class="h2" style="top:103mm">Nights In November</div>'
m1 += heat(111,"NAS",{4:"sk"},"30 of 30 good nights &nbsp;|&nbsp; 1 night with skipped files")
m1 += heat(131,"Cloud",{6:"ms"},"29 of 30 good nights &nbsp;|&nbsp; 1 night did not run")
m1 += LEG(151)
m1 += '<div class="h2" style="top:159mm">Data Protected Through The Month</div>'
# sparklines
def spark(x,y,name,pts,end):
    import math
    W,H=84,20
    mn,mx=min(pts),max(pts)
    coords=" ".join(f"{i*W/(len(pts)-1):.2f},{H-(p-mn)/(mx-mn)*(H-4)-2:.2f}" for i,p in enumerate(pts))
    ex,ey=W,H-(pts[-1]-mn)/(mx-mn)*(H-4)-2
    return f'''<div class="card" style="left:{x}mm;top:{y}mm;width:91mm;height:36mm"><div style="padding:3mm 4mm 0"><div style="font-size:8pt;color:#4a5a6e">{name}, files protected</div><div style="font-size:13pt;font-weight:bold;color:#1b4f8f">{end} <small style="font-size:8pt;color:#4a5a6e;font-weight:normal">files, up from 18,120 on 1 Nov</small></div></div>
<svg class="abs" style="left:4mm;top:15mm" width="{W}mm" height="{H}mm" viewBox="0 0 {W} {H}" preserveAspectRatio="none"><polyline points="{coords}" fill="none" stroke="#1b4f8f" stroke-width=".6" stroke-linejoin="round"/><circle cx="{ex}" cy="{ey:.2f}" r="1.1" fill="#1b4f8f"/></svg></div>'''
import random
random.seed(3)
p=[18120+int(i*13+random.randint(-4,6)) for i in range(30)]; p[-1]=18510
p2=[18120+int(i*13+random.randint(-6,4)) for i in range(30)]; p2[-1]=18495
m1 += spark(12,167,"NAS",p,"18,510")+spark(107,167,"Cloud",p2,"18,495")
m1 += '<div class="h2" style="top:209mm">Weekly Checks In November</div>'
m1 += '<table class="t" style="top:217mm">'+th(["Destination","Year","Last weekly check","Result"])+tr(["NAS","FY26-27","28 Nov 2026 18:00",stat("ok","Passed")])+tr(["Cloud","FY26-27","28 Nov 2026 19:00",stat("ok","Passed")])+'</table>'
m1 += '<div class="h2" style="top:246mm">Open Problems</div>'
m1 += f'''<div class="prob" style="top:254mm"><div style="display:flex;gap:2.5mm"><span style="color:#b3261e">{ic("warn",5)}</span><div><b>You must decide on this in the dashboard</b><br>Some files were in use, and AAM Backup skipped them (NAS-03). NAS, FY26-27, open since 4 Nov 2026.</div></div></div>'''
m1 += ftr(1,2,"Last check 28 Nov 2026")
open("monthly_p1.html","w",encoding="utf8").write(page(m1))

# ---------- monthly p2
m2 = hdr("AAM Backup Monthly Report","November 2026","Details")
m2 += '<div class="h2" style="top:33mm">Backups And Weekly Checks That Need Attention</div>'
m2 += '<table class="t" style="top:41mm">'+th(["Date","Destination","Status","Problem"])+tr(["4 Nov 2026","NAS, FY26-27",stat("sk","Some Files Skipped (2 files)"),"Some files were in use (NAS-03)"])+tr(["6 Nov 2026","Cloud, FY26-27",stat("ms","Did Not Run (1 time)"),"The night was missed. The cloud has no backup for this night."])+'</table>'
m2 += '<div class="h2" style="top:70mm">Calendar</div>'
# calendar: 2 mini month grids side by side per destination
def cal(x,y,name,special):
    h=f'<div class="abs" style="left:{x}mm;top:{y}mm;width:91mm"><div style="font-weight:bold;color:#1b4f8f;font-size:10pt;margin-bottom:1.5mm">{name}</div><div style="display:grid;grid-template-columns:repeat(7,1fr);gap:.8mm">'
    for w in "MTWTFSS": h+=f'<div style="text-align:center;font-size:6.5pt;color:#4a5a6e">{w}</div>'
    off=d0.weekday()
    for _ in range(off): h+='<div></div>'
    for i in range(30):
        s=special.get(i+1,"ok");cls={"ok":"s-ok","sk":"s-sk","ms":"s-ms"}[s];ico={"ok":"tick","sk":"warn","ms":"miss"}[s];col={"ok":"#0b6b3f","sk":"#7a3b00","ms":"#b3261e"}[s]
        h+=f'<div class="{cls}" style="height:8.6mm;border-radius:1.4mm;text-align:center;color:{col};padding-top:.6mm"><div style="font-size:6.2pt;font-weight:bold">{i+1}</div>{ic(ico,4)}</div>'
    return h+'</div></div>'
m2 += cal(12,78,"NAS",{4:"sk"})+cal(107,78,"Cloud",{6:"ms"})
m2 += LEG(150)
m2 += '<div class="h2" style="top:158mm">Week By Week</div>'
m2 += '<table class="t" style="top:166mm">'+th(["Week","NAS good nights","Cloud good nights","Weekly check","Notes"])+tr(["2 Nov to 8 Nov","7 of 7","6 of 7",stat("ok","Passed"),"4 Nov: 2 NAS files skipped. 6 Nov: cloud did not run."])+tr(["9 Nov to 15 Nov","7 of 7","7 of 7",stat("ok","Passed"),"-"])+tr(["16 Nov to 22 Nov","7 of 7","7 of 7",stat("ok","Passed"),"-"])+tr(["23 Nov to 29 Nov","7 of 7","7 of 7",stat("ok","Passed"),"-"])+'</table>'
m2 += '<div class="h2" style="top:208mm">Who Did What</div>'
m2 += '<table class="t" style="top:216mm">'+th(["Date And Time","Person","Action"])+tr(["3 Nov 2026 10:00","Anita","Pressed Run Backup Now for the NAS"])+tr(["5 Nov 2026 11:00","Rajesh","Pressed Verify Now for the cloud"])+tr(["12 Nov 2026 09:30","Rajesh","Changed Settings: Report email addresses"])+'</table><div class="abs" style="left:12mm;top:248mm;font-size:8pt;color:#4a5a6e">and 4 more. Full list: Audit Trail in the dashboard.</div>'
m2 += '<div class="h2" style="top:258mm">Email And Files</div><div class="abs" style="left:12mm;top:266mm;font-size:8.8pt">No email failed in this period. 9 emails sent. Every backup run of the month is in the attached CSV.</div>'
m2 += ftr(2,2,"Last check 28 Nov 2026")
open("monthly_p2.html","w",encoding="utf8").write(page(m2))
