# Screenshots of the real installer wizard with the values-file pre-fill (site rehearsal, P304). Starts the installer
# of a kit folder (a PrefillTest build: no administrator question), walks the pages with Win32 messages (WM_SETTEXT,
# BM_CLICK), saves each page with PrintWindow (works when other windows cover it) and cancels at the Wake page.
# Dummy values are typed for the source folder and the passwords. The NAS values must name ANOTHER PC (the installer
# refuses a NAS path on this PC). -FirstOnly: only the first question page.
#   .\tools\site_rehearsal\installer_screenshots.ps1 -Kit <kit copy> -OutDir docs\ui\installer\<folder> [-Prefix x_] [-FirstOnly]
param([string]$Kit, [string]$OutDir, [string]$Prefix = "", [switch]$FirstOnly)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System; using System.Text; using System.Collections.Generic; using System.Runtime.InteropServices;
public static class W32 {
  public delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc f, IntPtr l);
  [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr p, EnumProc f, IntPtr l);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr h);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, StringBuilder l);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, string l);
  [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, int m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h, IntPtr dc, uint flags);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  public static string Cls(IntPtr h) { var s = new StringBuilder(256); GetClassName(h, s, 256); return s.ToString(); }
  public static string Txt(IntPtr h) { int n = (int)SendMessage(h, 0x000E, IntPtr.Zero, IntPtr.Zero); var s = new StringBuilder(n + 2); SendMessage(h, 0x000D, (IntPtr)(n + 1), s); return s.ToString(); }
  public static List<IntPtr> Tops(string cls) { var r = new List<IntPtr>(); EnumWindows((h, l) => { if (Cls(h) == cls && IsWindowVisible(h)) r.Add(h); return true; }, IntPtr.Zero); return r; }
  public static List<IntPtr> Kids(IntPtr p) { var r = new List<IntPtr>(); EnumChildWindows(p, (h, l) => { r.Add(h); return true; }, IntPtr.Zero); return r; }
}
"@
[W32]::SetProcessDPIAware() | Out-Null
New-Item -ItemType Directory -Force $OutDir | Out-Null
$setup = Get-ChildItem $Kit -Filter "AAMBackupSetup-*.exe" | Select-Object -First 1
$proc = Start-Process -FilePath $setup.FullName -PassThru
function Win {
    for ($i = 0; $i -lt 100; $i++) { $t = [W32]::Tops("TWizardForm"); if ($t.Count) { return $t[0] }; Start-Sleep -Milliseconds 200 }
    throw "no wizard window"
}
function Visible($w) {
    @([W32]::Kids($w) | Where-Object { [W32]::IsWindowVisible($_) } | ForEach-Object {
        $r = New-Object W32+RECT; [W32]::GetWindowRect($_, [ref]$r) | Out-Null
        [pscustomobject]@{ H = $_; C = [W32]::Cls($_); T = [W32]::Txt($_); Top = $r.T; Left = $r.L; En = [W32]::IsWindowEnabled($_) } })
}
function Texts($w) { (Visible $w | Where-Object { $_.T -and $_.C -notmatch 'Edit' } | ForEach-Object { $_.T -replace "`r?`n", ' / ' }) -join " || " }
function Dialog {
    $d = [W32]::Tops("#32770"); foreach ($h in $d) { $p = 0; [W32]::GetWindowThreadProcessId($h, [ref]$p) | Out-Null; if ($p -eq $script:wpid) { return $h } }
    return $null
}
function Btn($w, $pat) {
    $b = Visible $w | Where-Object { $_.C -match 'Button' -and $_.T -match $pat -and $_.En } | Select-Object -First 1
    if (-not $b) { throw "no button $pat; texts: $(Texts $w)" }
    [W32]::PostMessage($b.H, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) | Out-Null  # BM_CLICK
    Start-Sleep -Milliseconds 1500
    $d = Dialog
    if ($d) { throw "dialog after ${pat}: $(Texts $d)" }
}
function Edits($w) { Visible $w | Where-Object { $_.C -match 'Edit' } | Sort-Object Top, Left }
function SetEdit($w, $i, $v) {
    $e = @(Edits $w)[$i]
    [W32]::SendMessage($e.H, 0x000C, [IntPtr]::Zero, $v) | Out-Null  # WM_SETTEXT
    Start-Sleep -Milliseconds 100
}
function Shot($w, $name) {
    [W32]::SetForegroundWindow($w) | Out-Null
    Start-Sleep -Milliseconds 700
    $r = New-Object W32+RECT
    [W32]::GetWindowRect($w, [ref]$r) | Out-Null
    $bmp = New-Object System.Drawing.Bitmap ($r.R - $r.L), ($r.B - $r.T)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $hdc = $g.GetHdc(); [W32]::PrintWindow($w, $hdc, 2) | Out-Null; $g.ReleaseHdc($hdc)
    $p = Join-Path $OutDir ($Prefix + $name + ".png")
    $bmp.Save($p, [System.Drawing.Imaging.ImageFormat]::Png)
    $g.Dispose(); $bmp.Dispose()
    "SHOT $p"
    "  texts: " + (Texts $w)
    "  edits: " + ((Edits $w | ForEach-Object { $_.C + '=' + $_.T }) -join " | ")
}
function NextUntil($w, $s) {
    for ($i = 0; $i -lt 25; $i++) { if ((Texts $w) -match [regex]::Escape($s)) { return }; Btn $w '^&?Next' }
    throw "page $s not reached; texts: $(Texts $w)"
}
try {
    $w = Win
    $p = 0; [W32]::GetWindowThreadProcessId($w, [ref]$p) | Out-Null; $script:wpid = $p
    Start-Sleep -Milliseconds 800
    NextUntil $w 'Firm name and the Google cloud storage'
    Shot $w "01_firm_and_cloud"
    if ($FirstOnly) { return }
    Btn $w '^&?Next'
    $src = Join-Path $env:TEMP "aam_reh\srcdata"; New-Item -ItemType Directory -Force $src | Out-Null
    SetEdit $w 0 $src
    Btn $w '^&?Next'          # source layout
    Btn $w '^&?Next'          # cloud key
    Shot $w "02_cloud_key"
    Btn $w '^&?Next'          # proxy
    Btn $w '^&?Next'          # email server
    Shot $w "03_email_server"
    Btn $w '^&?Next'          # email account
    SetEdit $w 1 "abcdabcdabcdabcd"
    Shot $w "04_email_account"
    Btn $w '^&?Next'          # recipients
    Shot $w "05_email_recipients"
    Btn $w '^&?Next'          # dashboard logins
    SetEdit $w 1 "Rehearsal-Pass-2026"
    SetEdit $w 2 "Rehearsal-Pass-2026"
    Btn $w '^&?Next'
    NextUntil $w 'A second copy on a network share'
    SetEdit $w 2 "Nas-Pass-2026"
    Shot $w "06_nas"
    Btn $w '^&?Next'
    Start-Sleep 3
    Shot $w "07_nas_wake"
} finally {
    if ($script:wpid) { Stop-Process -Id $script:wpid -Force -ErrorAction SilentlyContinue }
    if (-not $proc.HasExited) { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue }
}


