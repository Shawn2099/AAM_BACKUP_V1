# Drives the AAM Backup 2.1.1 setup wizard like a person: page by page, typing the answers, pressing the test
# buttons, taking a PNG of every page. Runs in the interactive session (session 1) as an elevated administrator
# (started by launch_task.ps1). Secrets are read from the machine-scope DPAPI files and typed straight into the
# fields; they are never logged or printed. Stops (leaves the setup open) at the first thing it does not expect.
param(
  [string]$Evidence = '',
  [string]$Setup = 'C:\v2trial_stage\AAMBackupSetup-2.1.1.exe'
)
$ErrorActionPreference = 'Stop'
. 'C:\v2trial_stage\fresh_install\fi_lib.ps1'
if (-not $Evidence) { $Evidence = (Get-Content C:\v2trial_stage\fresh_evidence_path.txt).Trim() }
$Run = Join-Path $Evidence 'run2'; $Shots = Join-Path $Run 'shots'
New-Item -ItemType Directory -Force $Shots | Out-Null
$LogFile = Join-Path $Run 'driver.log'
$Sec = 'C:\v2trial_stage\fresh_secrets'
$script:N = 0
$script:Results = [ordered]@{}

function Log([string]$m) { ('{0:HH:mm:ss} {1}' -f (Get-Date), $m) | Add-Content -Path $LogFile -Encoding utf8 }
function Fail([string]$m) { Log "STOP: $m"; Shoot 'stopped' | Out-Null; throw $m }
function Wiz { @(Get-SetupTops | ? { $_.Cls -eq 'TWizardForm' })[0] }
function Vis($w) { @(Get-Kids $w.H | ? { $_.Vis }) }
function Dialogs { @(Get-SetupTops | ? { $_.Cls -notin @('TWizardForm', 'TApplication') -and ($_.R - $_.L) -gt 80 }) }
function Title {
  $w = Wiz; if (-not $w) { return '' }
  $s = @(Vis $w | ? { $_.Cls -eq 'TNewStaticText' } | sort T)
  if ($s.Count) { return $s[0].Text.Trim() } else { return '' }
}
function Statics { $w = Wiz; @(Vis $w | ? { $_.Cls -eq 'TNewStaticText' } | sort T | % { $_.Text.Trim() }) }
function Edits {
  $w = Wiz; $k = Vis $w
  $combos = @($k | ? { $_.Cls -eq 'TNewComboBox' })
  @($k | ? { $_.Cls -match 'Edit$' } |
    ? { $e = $_; -not ($combos | ? { $e.L -ge $_.L -and $e.R -le $_.R -and $e.T -ge $_.T -and $e.B -le $_.B }) } | sort T)
}
function Button([string]$text) {
  $w = Wiz; @(Vis $w | ? { $_.Cls -eq 'TNewButton' -and $_.Text.Replace('&', '') -eq $text })[0]
}
function Shoot([string]$name, $win) {
  $script:N++
  $f = Join-Path $Shots ('{0:00}_{1}.png' -f $script:N, $name)
  if (-not $win) { $win = Wiz }
  if ($win) { Save-WinShot $win.H $f; Log "shot $f" }
  return $f
}
function Dump-Page([string]$tag) {
  $w = Wiz
  $o = Join-Path $Run ("tree_{0:00}_{1}.txt" -f $script:N, $tag)
  foreach ($k in (Vis $w)) {
    $t = if ($k.Cls -match 'Edit$|ComboBox') { '(field)' } else { $k.Text }
    "{0} en={1} '{2}' {3},{4},{5},{6}" -f $k.Cls, $k.En, ($t -replace "`r?`n", ' | '), $k.L, $k.T, $k.R, $k.B | Add-Content $o -Encoding utf8
  }
}
function Wait-For([scriptblock]$cond, [int]$sec, [string]$what) {
  $sw = [Diagnostics.Stopwatch]::StartNew()
  while ($sw.Elapsed.TotalSeconds -lt $sec) { $r = & $cond; if ($r) { return $r }; Start-Sleep -Milliseconds 400 }
  Fail "timeout ($sec s) waiting for $what"
}
function Set-Field([int]$i, [string]$value, [string]$what) {
  $e = @(Edits)
  if ($e.Count -le $i) { Fail "page has $($e.Count) edit boxes, need #$i for $what" }
  [void][W32]::SetForegroundWindow((Wiz).H)
  Set-Text $e[$i].H $value
}

# Dialog policy: returns the button to press, or $null to stop.
function Dialog-Answer([string]$text) {
  if ($text -match 'outside the night window') { return 'Yes' }
  if ($text -match 'already exists. Would you like to install to that folder anyway') { return 'Yes' }   # leftovers of the old upgrades stay after the uninstall
  if ($text -match 'Gmail app password has 16 letters') { return 'Yes' }
  return $null
}
function Handle-Dialog($d) {
  $kids = @(Get-Kids $d.H)
  $text = (($kids | ? { $_.Cls -match 'Static|Label|Edit' } | % { $_.Text }) -join ' ').Trim()
  $btns = @($kids | ? { $_.Cls -match 'Button' } | % { $_.Text.Replace('&', '') })
  Log "DIALOG: $($text -replace "`r?`n", ' | ') [buttons: $($btns -join ',')]"
  $short = 'dialog'
  if ($text -match 'night window') { $short = 'dialog_outside_night_window' } elseif ($text -match 'already exists') { $short = 'dialog_folder_exists' }
  $f = Shoot $short $d
  $script:Results["dialog_$($script:N)"] = $text
  $ans = Dialog-Answer $text
  if (-not $ans) { Fail "unexpected dialog: $text" }
  $b = @($kids | ? { $_.Cls -match 'Button' -and $_.Text.Replace('&', '') -eq $ans })[0]
  if (-not $b) { Fail "dialog has no button $ans" }
  Click-Ctl $b.H
  Wait-For { -not (Dialogs) } 15 'dialog to close' | Out-Null
}

# Press the main button (Next, Install or Finish) and wait for the next page; answer expected dialogs.
function Go([string]$btn = 'Next') {
  $before = Title
  $b = Button $btn
  if (-not $b) { Fail "no $btn button on page '$before'" }
  Wait-For { (Button $btn).En } 20 "$btn enabled" | Out-Null
  Log "press $btn on '$before'"
  Click-Ctl (Button $btn).H
  $sw = [Diagnostics.Stopwatch]::StartNew()
  while ($sw.Elapsed.TotalSeconds -lt 90) {
    Start-Sleep -Milliseconds 500
    $d = @(Dialogs)
    if ($d.Count) { Handle-Dialog $d[0]; $sw.Restart(); continue }
    $t = Title
    if ($t -and $t -ne $before) { return $t }
    if (-not (Wiz)) { return '(closed)' }
  }
  Fail "page '$before' did not change after $btn"
}

function Run-Test([string]$btnText, [string]$key) {
  $b = Button $btnText
  if (-not $b) { Fail "no button $btnText" }
  Log "press test button '$btnText'"
  Click-Ctl $b.H
  Start-Sleep 1
  $sw = [Diagnostics.Stopwatch]::StartNew()
  $res = $null
  while ($sw.Elapsed.TotalSeconds -lt 300) {
    Start-Sleep -Seconds 2
    $d = @(Dialogs); if ($d.Count) { Handle-Dialog $d[0] }
    $res = @(Statics | ? { $_ -match '^(Passed|Warning|Failed|Not tested\.|Skipped|Stopped)' })[0]
    if ($res) { break }
  }
  if (-not $res) { Fail "no result text for $btnText" }
  $script:Results[$key] = $res
  Log "TEST RESULT [$key]: $res"
  return $res
}

# ---------------------------------------------------------------------------------------------- start
Get-Process | ? { $_.Name -like 'AAMBackupSetup*' } | Stop-Process -Force -ErrorAction SilentlyContinue
$hash = (Get-FileHash $Setup -Algorithm SHA256).Hash
Log "setup file $Setup sha256 $hash"
if ($hash -ne '69F378F8F0C4442A894F7D67F66DF9FF57A12F50389A92072D6101B591C35B70') { Fail 'setup hash differs' }

# New dashboard Admin password: random, 16 letters and digits; saved only as machine DPAPI; never logged.
$chars = [char[]]('abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789')
$rng = New-Object Security.Cryptography.RNGCryptoServiceProvider
$adminPw = ''
while ($adminPw.Length -lt 16) {
  $bytes = New-Object byte[] 1; $rng.GetBytes($bytes)
  if ($bytes[0] -lt 232) { $adminPw += $chars[$bytes[0] % $chars.Length] }   # 232 = 4 x 58, no modulo bias
}
if ($adminPw -notmatch '[a-z]' -or $adminPw -notmatch '[A-Z]' -or $adminPw -notmatch '\d') { $adminPw = 'Ab3' + $adminPw.Substring(3) }
Protect-Machine $adminPw (Join-Path $Sec 'admin_password.dpapi')
Log 'admin password made and saved (DPAPI, LocalMachine)'

$smtpPw = Unprotect-Machine (Join-Path $Sec 'smtp_password.dpapi')
$nasPw = Unprotect-Machine (Join-Path $Sec 'nas_password.dpapi')

Start-Process $Setup
$null = Wait-For { Wiz } 60 'setup window'
Start-Sleep 2
$w = Wiz
[void][W32]::SetWindowPos($w.H, [IntPtr]::Zero, 10, 10, 0, 0, 0x0001 -bor 0x0040)
Log "setup window up; first page '$(Title)'"

$page = Title
$guard = 0
try {
while ($true) {
  if (++$guard -gt 60) { Fail 'too many pages' }
  $page = Title
  Log "PAGE: $page"
  switch -Regex ($page) {
    '^Welcome To AAM Backup Setup$' { Shoot 'welcome' | Out-Null; $script:Results['welcome_text'] = (Statics) -join ' | '; $next = Go }
    '^Before You Start$' { Shoot 'before_you_start' | Out-Null; $next = Go }
    '^Install Folder$' { Dump-Page 'folder'; Shoot 'install_folder' | Out-Null; $next = Go }
    '^Firm And Cloud$' {
      Dump-Page 'firm'
      Set-Field 0 'AAM Trial' 'firm'; Set-Field 1 'aam-backup-demo-innovizta' 'bucket'; Set-Field 2 'v2trial' 'prefix'
      Shoot 'firm_and_cloud' | Out-Null; $next = Go
    }
    '^Source Folder$' { Dump-Page 'source'; Set-Field 0 'E:\v2trial_source' 'source'; Shoot 'source_folder' | Out-Null; $next = Go }
    '^Source Layout$' { Dump-Page 'layout'; Shoot 'source_layout' | Out-Null; $next = Go }
    '^Cloud Key$' {
      Dump-Page 'key'
      Set-Field 0 (Join-Path $Sec 'gcs_key.json') 'key file'
      $null = Run-Test 'Test Cloud' 'test_cloud'
      Shoot 'cloud_key_after_test' | Out-Null; $next = Go
    }
    '^Internet$' { Dump-Page 'proxy'; Shoot 'internet' | Out-Null; $next = Go }
    '^Email Server$' { Dump-Page 'mailsrv'; Shoot 'email_server' | Out-Null; $next = Go }
    '^Email Account$' {
      Dump-Page 'mailacct'
      Set-Field 0 'client.test.innovizta@gmail.com' 'mail user'; Set-Field 1 $smtpPw 'mail password'
      Set-Field 2 'client.test.innovizta@gmail.com' 'sender'
      Shoot 'email_account' | Out-Null; $next = Go
    }
    '^Email Recipients$' {
      Dump-Page 'recips'
      Set-Field 0 'shawnanish007@gmail.com, innoviztatechnologies@gmail.com' 'alerts'
      Set-Field 1 'innoviztatechnologies@gmail.com, shawnachirappuram@gmail.com' 'reports'
      $null = Run-Test 'Send Test Email' 'test_email'
      Shoot 'email_recipients_after_test' | Out-Null; $next = Go
    }
    '^Dashboard Logins$' {
      Dump-Page 'logins'
      Set-Field 0 'Admin' 'admin name'; Set-Field 1 $adminPw 'admin pw'; Set-Field 2 $adminPw 'admin pw again'
      Shoot 'dashboard_logins' | Out-Null; $next = Go
    }
    '^Dashboard User' { Dump-Page 'user'; Shoot 'dashboard_user' | Out-Null; $next = Go }
    '^Dashboard Port$' { Dump-Page 'port'; Set-Field 0 '8443' 'port'; Shoot 'dashboard_port' | Out-Null; $next = Go }
    '^Backup Times$' {
      Dump-Page 'times'
      $t0 = Get-Date
      $c = $t0.AddMinutes(8); $c = $c.AddSeconds(60 - $c.Second).AddMilliseconds(-$c.Millisecond)   # whole minute, rounded up
      $cn = $c.AddMinutes(1)
      $script:Results['cloud_time_set'] = $c.ToString('HH:mm'); $script:Results['nas_time_set'] = $cn.ToString('HH:mm')
      Set-Field 0 $c.ToString('HH:mm') 'cloud time'; Set-Field 2 $cn.ToString('HH:mm') 'nas time'
      Log "times typed at $($t0.ToString('HH:mm:ss')): cloud $($c.ToString('HH:mm')) NAS $($cn.ToString('HH:mm'))"
      Shoot 'backup_times' | Out-Null; $next = Go
    }
    '^Night Window And Reports$' { Dump-Page 'window'; Shoot 'night_window_and_reports' | Out-Null; $next = Go }
    '^NAS \(Optional\)$' {
      Dump-Page 'nas'
      Set-Field 0 '\\DESKTOP-N7II2M6\aam_nas\v2trial' 'nas path'; Set-Field 1 'DESKTOP-N7II2M6\aambackup' 'nas user'
      Set-Field 2 $nasPw 'nas password'
      $null = Run-Test 'Test NAS' 'test_nas'
      Shoot 'nas_after_test' | Out-Null; $next = Go
    }
    '^NAS Wake-Up' { Dump-Page 'wake'; Shoot 'nas_wake_up' | Out-Null; $next = Go }
    '^Checks Before Install$' {
      Dump-Page 'checks0'
      $null = Wait-For { $s = Statics; ($s -join ' ') -match 'All checks passed|Nothing stops the install|Setup cannot continue|did not run' } 180 'checks'
      Start-Sleep 2
      $w = Wiz
      $memo = @(Vis $w | ? { $_.Cls -eq 'TNewMemo' })[0]
      $txt = if ($memo) { $memo.Text } else { '' }
      Set-Content (Join-Path $Run 'checks_before_install.txt') (((Statics) -join "`r`n") + "`r`n`r`n" + $txt) -Encoding utf8
      $script:Results['checks_summary'] = (Statics | ? { $_ -match 'checks|Setup cannot|Nothing stops' } | select -First 1)
      Shoot 'checks_before_install' | Out-Null
      if ((Statics) -join ' ' -match 'Setup cannot continue') { Fail 'Checks Before Install has a failed row' }
      $next = Go
    }
    '^Ready To Install$' {
      Dump-Page 'ready'
      $w = Wiz
      $memo = @(Vis $w | ? { $_.Cls -match 'Memo|RichEdit' })[0]
      if ($memo) { Set-Content (Join-Path $Run 'ready_to_install.txt') $memo.Text -Encoding utf8 }
      Shoot 'ready_to_install' | Out-Null
      $next = Go 'Install'
    }
    '^Installing$|^Install Report$|AAM Backup Setup Is Complete' {
      if ($page -match 'Installing') { Log 'installing...'; $null = Wait-For { (Title) -notmatch '^Installing' } 900 'install to finish'; continue }
      if ($page -match 'Install Report') {
        $w = Wiz
        $rep = @(Vis $w | ? { $_.Cls -match 'RichEdit' })[0]
        if ($rep) { Set-Content (Join-Path $Run 'install_report.txt') $rep.Text -Encoding utf8 }
        Shoot 'install_report' | Out-Null
        $next = Go
      } else {
        $w = Wiz
        Dump-Page 'finish'
        Shoot 'finish_open_the_dashboard' | Out-Null
        $script:Results['finish_text'] = (Statics) -join ' | '
        $lb = @(Vis $w | ? { $_.Cls -match 'CheckListBox' })[0]
        Log "finish page check list present: $([bool]$lb)"
        $null = Go 'Finish'
        Log 'Finish pressed'
        $script:Results | ConvertTo-Json | Set-Content (Join-Path $Run 'results.json') -Encoding utf8
        Log 'DRIVER DONE'
        return
      }
    }
    default {
      if (-not $page) { Start-Sleep 1; continue }
      Dump-Page 'unknown'; Fail "unknown page '$page'"
    }
  }
  $script:Results | ConvertTo-Json | Set-Content (Join-Path $Run 'results.json') -Encoding utf8
}
} catch { Log ("ERROR: " + $_.Exception.Message + ' at ' + $_.InvocationInfo.PositionMessage); throw }
