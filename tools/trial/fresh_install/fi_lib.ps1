# Helpers for driving the Inno Setup wizard from PowerShell 5.1 inside the interactive session.
# Win32: enumerate windows and controls, set text, click (PostMessage, so a modal box cannot deadlock the driver).
Add-Type -AssemblyName System.Drawing
Add-Type -AssemblyName System.Security
Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
public class W32 {
  public delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc p, IntPtr l);
  [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc p, IntPtr l);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr h);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetClassName(IntPtr h, StringBuilder sb, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetWindowText(IntPtr h, StringBuilder sb, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, string l);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, StringBuilder l);
  [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, int m, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern int GetDlgCtrlID(IntPtr h);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessageTimeout(IntPtr h, int m, IntPtr w, StringBuilder l, uint flags, uint to, out IntPtr res);
  [DllImport("user32.dll")] public static extern IntPtr SendMessageTimeout(IntPtr h, int m, IntPtr w, IntPtr l, uint flags, uint to, out IntPtr res);
  [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h, IntPtr hdc, uint flags);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  public static List<IntPtr> Tops(uint pid) {
    var r = new List<IntPtr>();
    EnumWindows((h, l) => { uint p; GetWindowThreadProcessId(h, out p); if (p == pid && IsWindowVisible(h)) r.Add(h); return true; }, IntPtr.Zero);
    return r;
  }
  public static List<IntPtr> Kids(IntPtr parent) {
    var r = new List<IntPtr>();
    EnumChildWindows(parent, (h, l) => { r.Add(h); return true; }, IntPtr.Zero);
    return r;
  }
  public static string Cls(IntPtr h) { var sb = new StringBuilder(256); GetClassName(h, sb, 256); return sb.ToString(); }
  public static string Txt(IntPtr h) {
    IntPtr res;
    if (SendMessageTimeout(h, 0x000E, IntPtr.Zero, IntPtr.Zero, 2, 1500, out res) == IntPtr.Zero) return null; // WM_GETTEXTLENGTH
    int n = (int)res;
    var sb = new StringBuilder(n + 2);
    if (SendMessageTimeout(h, 0x000D, (IntPtr)(n + 1), sb, 2, 1500, out res) == IntPtr.Zero) return null; // WM_GETTEXT
    return sb.ToString();
  }
}
'@
[void][W32]::SetProcessDPIAware()

function Get-Ctl([IntPtr]$h) {
  $r = New-Object W32+RECT; [void][W32]::GetWindowRect($h, [ref]$r)
  [pscustomobject]@{ H=$h; Cls=[W32]::Cls($h); Text=[string][W32]::Txt($h); Vis=[W32]::IsWindowVisible($h); En=[W32]::IsWindowEnabled($h); L=$r.L; T=$r.T; R=$r.R; B=$r.B }
}
function Get-Kids([IntPtr]$h) { foreach ($k in [W32]::Kids($h)) { Get-Ctl $k } }
function Get-Tops([int]$procId) { foreach ($t in [W32]::Tops([uint32]$procId)) { Get-Ctl $t } }

function Save-Shot([string]$path, $rects) {
  # rects: array of controls (with L,T,R,B); captures their union.
  $l = ($rects | Measure L -Minimum).Minimum; $t = ($rects | Measure T -Minimum).Minimum
  $r = ($rects | Measure R -Maximum).Maximum; $b = ($rects | Measure B -Maximum).Maximum
  $w = [Math]::Max(1, $r - $l); $hh = [Math]::Max(1, $b - $t)
  $bmp = New-Object Drawing.Bitmap $w, $hh
  $g = [Drawing.Graphics]::FromImage($bmp)
  $g.CopyFromScreen($l, $t, 0, 0, (New-Object Drawing.Size $w, $hh))
  $g.Dispose(); $bmp.Save($path, [Drawing.Imaging.ImageFormat]::Png); $bmp.Dispose()
}
function Set-Text([IntPtr]$h, [string]$s) { [void][W32]::SendMessage($h, 0x000C, [IntPtr]::Zero, $s) }  # WM_SETTEXT
function Click-Ctl([IntPtr]$h) { [void][W32]::PostMessage($h, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) }   # BM_CLICK
function Get-Check([IntPtr]$h) { [int][W32]::SendMessage($h, 0x00F0, [IntPtr]::Zero, [IntPtr]::Zero) }     # BM_GETCHECK

function Protect-Machine([string]$value, [string]$path) {
  $b = [Security.Cryptography.ProtectedData]::Protect([Text.Encoding]::UTF8.GetBytes($value), $null, 'LocalMachine')
  [IO.File]::WriteAllBytes($path, $b)
}
function Unprotect-Machine([string]$path) {
  [Text.Encoding]::UTF8.GetString([Security.Cryptography.ProtectedData]::Unprotect([IO.File]::ReadAllBytes($path), $null, 'LocalMachine'))
}

# The Inno setup is a launcher process plus the real "<name>.tmp" process; windows belong to the .tmp one.
function Get-SetupTops {
  $ids = @(Get-Process -ErrorAction SilentlyContinue | ? { $_.Name -like 'AAMBackupSetup*' } | % Id)
  foreach ($i in $ids) { Get-Tops $i }
}
function Dump-Tree([string]$file) {
  foreach ($t in (Get-SetupTops)) {
    "TOP $($t.H) [$($t.Cls)] '$($t.Text)' $($t.L),$($t.T),$($t.R),$($t.B)" | Out-File $file -Append -Encoding utf8
    foreach ($k in (Get-Kids $t.H)) { "   $($k.H) [$($k.Cls)] vis=$($k.Vis) en=$($k.En) '$($k.Text)' $($k.L),$($k.T),$($k.R),$($k.B)" | Out-File $file -Append -Encoding utf8 }
  }
}

# Capture one window by PrintWindow (works when the screen surface is not repainted).
function Save-WinShot([IntPtr]$h, [string]$path) {
  $r = New-Object W32+RECT; [void][W32]::GetWindowRect($h, [ref]$r)
  $w = $r.R - $r.L; $hh = $r.B - $r.T
  $bmp = New-Object Drawing.Bitmap $w, $hh
  $g = [Drawing.Graphics]::FromImage($bmp); $dc = $g.GetHdc()
  [void][W32]::PrintWindow($h, $dc, 2)
  $g.ReleaseHdc($dc); $g.Dispose(); $bmp.Save($path, [Drawing.Imaging.ImageFormat]::Png); $bmp.Dispose()
}
