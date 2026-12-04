# Builds the 14-night trial source on the trial box (run ON THE BOX, elevated or not):
#   E:\v2trial_source\FY26-27  (current year, about 290 MB: realistic client folders, mixed sizes, odd names)
#   E:\v2trial_source\FY25-26  (a few files)
# Content is random bytes (incompressible), names are realistic. Safe to re-run: it stops if the folder exists
# unless -Force. Malayalam letters are built from code points so the script has no non-ASCII text.
param(
    [string]$Root = 'E:\v2trial_source',
    [int]$TargetMB = 290,
    [switch]$Force
)
$ErrorActionPreference = 'Stop'
if ((Test-Path $Root) -and -not $Force) { throw "$Root exists; use -Force to add to it" }
$rng = [Security.Cryptography.RandomNumberGenerator]::Create()
$script:total = 0
function NewFile([string]$path, [long]$bytes) {
    $dir = Split-Path $path
    if (-not (Test-Path -LiteralPath $dir)) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
    $fs = [IO.File]::Create($path)
    try {
        $buf = New-Object byte[] (1MB)
        $left = $bytes
        while ($left -gt 0) {
            $n = [int][Math]::Min($left, $buf.Length)
            $rng.GetBytes($buf)
            $fs.Write($buf, 0, $n)
            $left -= $n
        }
    } finally { $fs.Dispose() }
    $script:total += $bytes
}
function Mal([int[]]$cp) { -join ($cp | % { [char]$_ }) }
$mlClient = Mal 0x0D15,0x0D4D,0x0D32,0x0D2F,0x0D28,0x0D4D,0x0D31,0x0D4D            # klayantu
$mlBills  = Mal 0x0D2C,0x0D3F,0x0D32,0x0D4D,0x0D32,0x0D41,0x0D15,0x0D7E            # billukal
$mlTax    = Mal 0x0D28,0x0D3F,0x0D15,0x0D41,0x0D24,0x0D3F                           # nikuthi

$fy = Join-Path $Root 'FY26-27'
$clients = 'Mathew & Sons Traders','Nair Textiles (P) Ltd','Kumar Constructions','Dr. Thomas Clinic','Sreeja Boutique',
           'Pillai Agro Exports',"St. Mary's Trust",'Varghese Hardware','Lakshmi Jewellers','Iyer Software Solutions',
           'Joseph Bakers','Menon Auto Spares'
$subs = 'GST Returns','Income Tax','Audit','Bank Statements','Payroll','Invoices'
$rand = New-Object Random 2627
$exts = '.pdf','.xlsx','.docx','.csv','.jpg'
$smallBudget = [long]($TargetMB * 1MB * 0.55)
$ci = 0
foreach ($c in $clients) {
    $ci++
    foreach ($s in $subs) {
        $n = $rand.Next(2, 6)
        for ($i = 1; $i -le $n; $i++) {
            $ext = $exts[$rand.Next($exts.Count)]
            $kb = switch ($ext) { '.pdf' { $rand.Next(60, 1800) } '.xlsx' { $rand.Next(20, 700) } '.docx' { $rand.Next(15, 400) } '.csv' { $rand.Next(5, 200) } default { $rand.Next(300, 3500) } }
            NewFile (Join-Path $fy "$c\$s\$('{0:D2}' -f $i)_$($s -replace ' ','_')_2026-27$ext") ($kb * 1KB)
        }
    }
}
# larger files: Tally data and scans
NewFile "$fy\Mathew & Sons Traders\Audit\Tally Backup 2026-27.zip" 48MB
NewFile "$fy\Nair Textiles (P) Ltd\Audit\Tally Data Mar2026.zip" 36MB
NewFile "$fy\Kumar Constructions\Invoices\Scanned Bills Q1.pdf" 42MB
NewFile "$fy\Lakshmi Jewellers\Bank Statements\Statement_Apr-Sep_scan.pdf" 28MB
NewFile "$fy\Pillai Agro Exports\Audit\Export_Docs_Bundle.zip" 22MB
# odd, long and Malayalam names
NewFile "$fy\$mlClient $mlBills\$mlTax 2026.pdf" 380KB
NewFile "$fy\$mlClient $mlBills\$mlClient list.xlsx" 95KB
NewFile "$fy\Sreeja Boutique\GST Returns\GSTR-3B Apr 2026 (final) - copy (2) - corrected for ITC reversal & late fee.pdf" 210KB
NewFile ("$fy\Iyer Software Solutions\Audit\" + ('Very long file name for stress ' * 7) + '2026-27.docx') 120KB
NewFile "$fy\Joseph Bakers\Invoices\Invoice #1042 100% paid [ok].pdf" 64KB
NewFile "$fy\Joseph Bakers\Invoices\caf$([char]0xE9) receipt.jpg" 900KB
NewFile "$fy\Menon Auto Spares\Payroll\  leading and  double  spaces .xlsx" 40KB
NewFile "$fy\Dr. Thomas Clinic\Income Tax\ITR-V 2025-26.pdf" 150KB
# an Office lock file (hidden, 165 bytes, as Word and Excel make) beside a real workbook
NewFile "$fy\Varghese Hardware\Audit\Final Accounts 2026-27.xlsx" 310KB
$lock = "$fy\Varghese Hardware\Audit\~`$Final Accounts 2026-27.xlsx"
NewFile $lock 165
(Get-Item -LiteralPath $lock -Force).Attributes = 'Hidden'
# a daily-change area (tools\trial\daily_change.ps1 works in it)
New-Item -ItemType Directory -Force "$fy\Daily Work" | Out-Null
# fill the rest of the budget with mid-size files
$left = [long]($TargetMB * 1MB) - $script:total
$k = 0
while ($left -gt 3MB) {
    $k++
    $c = $clients[$rand.Next($clients.Count)]; $s = $subs[$rand.Next($subs.Count)]
    $sz = [long]$rand.Next(1, 6) * 1MB
    NewFile (Join-Path $fy "$c\$s\Working_Paper_$k.xlsx") $sz
    $left -= $sz
}
# the older year: a few files
$old = Join-Path $Root 'FY25-26'
foreach ($c in $clients[0..3]) {
    NewFile "$old\$c\ITR 2025-26.pdf" ($rand.Next(200, 900) * 1KB)
    NewFile "$old\$c\Final Accounts 2025-26.xlsx" ($rand.Next(100, 600) * 1KB)
}
NewFile "$old\Kumar Constructions\Audit\Audit Report 2025-26.pdf" 5MB
$files = Get-ChildItem $Root -Recurse -File -Force
"files: $($files.Count)  size MB: $([math]::Round(($files | Measure-Object Length -Sum).Sum / 1MB, 1))"
