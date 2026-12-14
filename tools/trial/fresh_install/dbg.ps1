. C:\v2trial_stage\fresh_install\dash_lib.ps1
Browser-Start
try {
  "href: " + (Js 'location.href'); "title: " + (Js 'document.title'); "text: "
  "health: " + (Js "fetch('/health').then(r=>r.status).catch(e=>'ERR '+e)")
} finally { Browser-Stop }
