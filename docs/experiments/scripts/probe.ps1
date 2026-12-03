# One operation on a path from a separate process. Prints OK or the Win32 message.
param($op,$p)
try{
 switch($op){
  'read'   { [void][IO.File]::ReadAllBytes($p) }
  'readShared' { $f=[IO.File]::Open($p,'Open','Read','ReadWrite,Delete'); try{ $b=New-Object byte[] 4096; [void]$f.Read($b,0,4096)} finally{$f.Close()} }
  'copy'   { [IO.File]::Copy($p,"$p.cpy",$true) }
  'rename' { [IO.File]::Move($p,"$p.ren") }
  'move'   { $d=Join-Path (Split-Path (Split-Path $p)) 'elsewhere'; New-Item -ItemType Directory -Force $d|Out-Null; [IO.File]::Move($p,(Join-Path $d (Split-Path $p -Leaf))) }
  'delete' { [IO.File]::Delete($p); if([IO.Directory]::GetFiles((Split-Path $p)).Count){ 'OK (delete pending: name still listed)'; exit } }
  'write'  { [IO.File]::WriteAllText($p,'overwritten') }
  'renfolder' { [IO.Directory]::Move((Split-Path $p),((Split-Path $p)+'_ren')) }
 }
 'OK'
}catch{ 'FAIL: '+$_.Exception.InnerException.Message.Trim() }
