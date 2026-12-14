# Makes docs\handover\SITE_PROBLEM_CARD.md: the one-page offline card "If something goes wrong on site".
# The rows come from the programs themselves, so the card cannot drift from the screens:
#   - AAM Cloud Setup: its problem table (AAMCloudSetup.exe -problems, the KnownProblems table in problems.go),
#     plus the few Cloud Setup texts outside that table (each one checked against the Go source by the test);
#   - the NAS file: every [FAILED] line of v2\installer\tools\nas\nas_common.cmd with its own Fix line;
#   - the installer: the Failed texts of the test buttons and of Checks Before Install (v2\internal\setup\check.go and
#     v2\installer\aam.iss), each row checked against those files by the test.
#   .\tools\support_kit\make_problem_card.ps1                 writes docs\handover\SITE_PROBLEM_CARD.md
#   .\tools\support_kit\make_problem_card.ps1 -Check          exit 1 if the committed card is not what the sources make
#   -CloudSetupExe <exe>   use this AAMCloudSetup.exe for the table (default: go run in tools\cloudsetup)
# Test: tools\support_kit\problem_card_test.ps1. build_kit.ps1 runs -Check and refuses to build a kit from a stale card.
param(
    [string]$CloudSetupExe = "",
    [string]$Out = "",
    [switch]$Check
)
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Split-Path -Parent (Split-Path -Parent $here)
if (-not $Out) { $Out = Join-Path $root "docs\handover\SITE_PROBLEM_CARD.md" }

# ---- the curated rows. Src = a piece of text that must be in that file (the test checks it), so a changed screen
# text breaks the test and the row is looked at again. "See" uses [name] for a name the program fills in.
$CloudExtra = @(
    @{ See = '[FAILED] This is a TEST KIT (in 0 - CHECK THIS KIT.cmd)'; Do = 'The gcloud zip of this kit is a fake for tests. Build the kit again at the office without -TestGcloudDir (OWNER_REHEARSAL, step 1). Never take a kit that is not READY to a client.'; File = 'tools\support_kit\CHECK_THIS_KIT.template.cmd'; Src = '[FAILED] This is a TEST KIT' },
    @{ See = '[FAILED] Cloud Setup check (in 0 - CHECK THIS KIT.cmd)'; Do = 'AAMCloudSetup.exe or the gcloud zip in the kit folder gcloud is missing or changed (the lines above it say which). Extract the kit again from the original zip, or copy it again from the office.'; File = 'tools\support_kit\CHECK_THIS_KIT.template.cmd'; Src = '[FAILED] Cloud Setup check' },
    @{ See = '[FAILED] The path of the kit folder is longer than 150 characters. (in 0 - CHECK THIS KIT.cmd)'; Do = 'Move the kit folder to a short path, for example C:\AAMKit or the top of the pen drive.'; File = 'tools\support_kit\CHECK_THIS_KIT.template.cmd'; Src = 'The path of the kit folder is longer than 150 characters.' },
    @{ See = 'Double-click on a kit file: the window closes at once, or "The system cannot find the path specified." (the kit folder name has a word between two % signs, such as %TEMP%)'; Do = 'Windows changes such a path before the file starts. Move the kit to C:\AAMKit or the top of the pen drive, with no % or ! in any folder name. Then run 0 - CHECK THIS KIT.cmd again.'; File = 'tools\support_kit\CHECK_THIS_KIT.template.cmd'; Src = 'such as %TEMP%. Windows itself' },
    @{ See = 'Ctrl+V in the installer pastes other text or nothing (the app password was on the clipboard)'; Do = 'Something else was copied in between. Press C and Enter in the AAM Cloud Setup window: the app password is on the clipboard again. Paste it again. If that window is closed: type the 16 letters, or make a new app password.'; File = 'tools\cloudsetup\clipboard.go'; Src = 'Press C and Enter to copy the app password again.' },
    @{ See = 'The clipboard did not work. (after C in AAM Cloud Setup)'; Do = 'Another program holds the clipboard. Press C and Enter again. Or type the 16 letters in the installer (from the Google App passwords page), or make a new app password.'; File = 'tools\cloudsetup\clipboard.go'; Src = 'The clipboard did not work. Type the 16 letters' },
    @{ See = 'The Google tools could not be prepared: ... (when AAM Cloud Setup starts)'; Do = 'Do the Fix: line under it (the table above has each one). The first start on a PC unpacks the Google tools: about 1-3 minutes, about 1 GB free space.'; File = 'tools\cloudsetup\main.go'; Src = 'The Google tools could not be prepared: ' },
    @{ See = 'Sign-in failed: ... (for example a timeout after 15 minutes)'; Do = 'Do the Fix: line under it. Close the private window and run 1 - Run AAM Cloud Setup.cmd again. Sign in within 15 minutes and press Allow.'; File = 'tools\cloudsetup\main.go'; Src = 'Sign-in failed: %s' },
    @{ See = 'NOT READY.'; Do = 'Read the Fix: line above it, do it, then run the tool again with the same answers. It makes no duplicates. Do not install until it says READY.'; File = 'tools\cloudsetup\app.go'; Src = 'NOT READY.' },
    @{ See = 'An app password has 16 letters (a to z), and you typed [n] characters.'; Do = 'Copy the 16 letters from the Google App passwords page again (not the Google password). Spaces do not matter.'; File = 'tools\cloudsetup\mail.go'; Src = 'An app password has 16 letters (a to z), and you typed' },
    @{ See = 'E-mail test: Failed: Login ... Google refused the login.'; Do = '2-Step Verification must be ON for this Gmail; paste the APP password, not the Google password; if the Google password was changed after, make a new app password.'; File = 'tools\cloudsetup\mail.go'; Src = 'Google refused the login.' },
    @{ See = 'E-mail test: Failed: Connect ... This PC cannot reach smtp.gmail.com on port 587.'; Do = 'A firewall blocks port 587. Ask the IT person to allow it, or type skip: the installer has its own Send Test Email button.'; File = 'tools\cloudsetup\mail.go'; Src = 'This PC cannot reach %s on port %d.' },
    @{ See = 'E-mail test: Failed: Secure login ... The secure connection failed.'; Do = 'A proxy or an antivirus program changes the connection. Try on another network (for example a phone hotspot).'; File = 'tools\cloudsetup\mail.go'; Src = 'The secure connection failed.' },
    @{ See = 'E-mail test: Failed: Recipient ... Google refused the address [address].'; Do = 'Type the test address again, without spaces.'; File = 'tools\cloudsetup\mail.go'; Src = 'Google refused the address ' }
)

$Installer = @(
    # The first question page (Firm And Cloud): the note on the values files (P312)
    @{ See = 'Firm And Cloud page note:AAM Cloud values.txt (nothing in it could be used: type the values)'; Do = 'The file is empty or is not a values file (or it was changed by hand). Copy it again from where AAM Cloud Setup or the NAS file saved it, then press Load Values File... on that page. Or type the values.'; File = 'v2\installer\aam.iss'; Src = 'nothing in it could be used: type the values' },
    @{ See = 'Firm And Cloud page note:Cloud Key File: [name] is not next to setup.'; Do = 'Copy that key file into the kit folder, next to 3 - Install AAM Backup.cmd (not into the NAS folder). Or choose it on the Cloud Key page.'; File = 'v2\installer\aam.iss'; Src = ' is not next to setup. Copy it into the kit folder' },
    @{ See = 'Firm And Cloud page note:Cloud Key File: [n] key files (*-aam-key*.json) are next to setup.'; Do = 'A key of another client may be left in the kit folder. On the Cloud Key page choose the key of this client (its name starts with the firm name). Run CLEAN UP.cmd after the install.'; File = 'v2\installer\aam.iss'; Src = ' key files (*-aam-key*.json) are next to setup.' },
    # Checks Before Install (group preinstall)
    @{ See = 'Checks Before Install: Setup does not run with administrator rights'; Do = 'Close the setup. Right-click 3 - Install AAM Backup.cmd or the setup file, Run as administrator.'; File = 'v2\internal\setup\check.go'; Src = 'Setup does not run with administrator rights' },
    @{ See = 'Checks Before Install: [Windows] is too old for AAM Backup / is not 64-bit'; Do = 'The main server needs Windows Server 2016 or Windows 10 (64-bit) or newer. Stop: tell the office.'; File = 'v2\internal\setup\check.go'; Src = '%s is too old for AAM Backup' },
    @{ See = 'Checks Before Install: Only [n] MB free on C:'; Do = 'Make free space on the system drive (500 MB at least, 2 GB is better). Then press Check Again.'; File = 'v2\internal\setup\check.go'; Src = 'Only %d MB free on %s' },
    @{ See = 'Checks Before Install: Port [n] is used by another program'; Do = 'Go back to Dashboard Port. Choose another port (for example 8444). Then press Check Again.'; File = 'v2\internal\setup\check.go'; Src = 'Port %d is used by another program' },
    @{ See = 'Checks Before Install: You did not choose a source folder / The folder [path] does not exist / is a file, not a folder'; Do = 'Go back to Source Folder. Choose the folder that holds the data (open it in File Explorer first to check the path).'; File = 'v2\internal\setup\check.go'; Src = 'The folder %s does not exist' },
    @{ See = 'Checks Before Install: The clock is [time] different from internet time'; Do = 'Correct the Windows clock and the time zone (India). Then press Check Again.'; File = 'v2\internal\setup\check.go'; Src = 'The clock is %s different from internet time' },
    @{ See = 'Checks Before Install: The Volume Shadow Copy service is missing / is disabled'; Do = 'Open Services. Set Volume Shadow Copy to Manual. Then press Check Again.'; File = 'v2\internal\setup\check.go'; Src = 'The Volume Shadow Copy service is disabled' },
    @{ See = 'The checks did not run ([reason]).'; Do = 'Press Check Again. If it repeats, an antivirus program may block aam.exe in the temp folder: allow it, then Check Again.'; File = 'v2\installer\aam.iss'; Src = 'The checks did not run (' },
    @{ See = 'A test button: Not tested. The test did not run: [reason].'; Do = 'Press the test button again. You can skip it and test later on the dashboard: Settings, section Check And Restart, Check Now (for email: section Email, Send Test Email).'; File = 'v2\installer\aam.iss'; Src = 'The test did not run: ' },
    # Test Cloud
    @{ See = 'Test Cloud: This is not a Google service account key file (JSON).'; Do = 'Choose the [firm]-aam-key.json that Cloud Setup saved in the kit folder (not AAM Cloud values.txt).'; File = 'v2\internal\setup\check.go'; Src = 'This is not a Google service account key file (JSON).' },
    @{ See = 'Test Cloud: Google did not accept the key. The key can be deleted or turned off.'; Do = 'Run AAM Cloud Setup again with the same answers (it makes a new key). Choose the new key file and test again.'; File = 'v2\internal\setup\check.go'; Src = 'Google did not accept the key.' },
    @{ See = 'Test Cloud: AAM Backup did not find the cloud storage [name].'; Do = 'Copy the Cloud Storage Name exactly from AAM Cloud values.txt (small letters, no spaces). Wait one minute after Cloud Setup, then test again.'; File = 'v2\internal\setup\check.go'; Src = 'AAM Backup did not find the cloud storage %s.' },
    @{ See = 'Test Cloud: The key works, but it cannot write to [name].'; Do = 'Wait one minute and test again. If it repeats, run AAM Cloud Setup again with the same answers: it gives the role again.'; File = 'v2\internal\setup\check.go'; Src = 'The key works, but it cannot write to %s.' },
    @{ See = 'Test Cloud: Google Cloud did not accept the request (account or quota).'; Do = 'The billing of the Google account is closed or the card failed. Open console.cloud.google.com/billing in the private window and fix it.'; File = 'v2\internal\setup\check.go'; Src = 'Google Cloud did not accept the request (account or quota).' },
    @{ See = 'Test Cloud: AAM Backup could not start the copy tool rclone.exe.'; Do = 'An antivirus program may block it. Run 0 - CHECK THIS KIT.cmd; if the kit is good, allow the setup in the antivirus and try again.'; File = 'v2\internal\setup\check.go'; Src = 'AAM Backup could not start the copy tool %s.' },
    @{ See = 'Test Cloud: AAM Backup could not connect to Google Cloud.'; Do = 'Check the internet on the main server (port 443). If the office uses a proxy, type it on the Internet page.'; File = 'v2\internal\setup\check.go'; Src = 'AAM Backup could not connect to Google Cloud.' },
    # Send Test Email
    @{ See = 'Send Test Email: The email server did not accept the login.'; Do = 'Paste the 16-letter app password again (Ctrl+V). If it was lost, make a new one: Cloud Setup again, e-mail step.'; File = 'v2\internal\setup\check.go'; Src = 'The email server did not accept the login.' },
    @{ See = 'Send Test Email: AAM Backup did not find the email server [name].'; Do = 'Email Server Name must be smtp.gmail.com. Check the internet.'; File = 'v2\internal\setup\check.go'; Src = 'AAM Backup did not find the email server %s.' },
    @{ See = 'Send Test Email: The email server does not offer a secure connection on this port.'; Do = 'Email Port must be 587.'; File = 'v2\internal\setup\check.go'; Src = 'The email server does not offer a secure connection on this port.' },
    @{ See = 'Send Test Email: The email server does not let [account] send email as [sender].'; Do = 'Leave Sender Address empty.'; File = 'v2\internal\setup\check.go'; Src = 'The email server does not let %s send email as %s.' },
    @{ See = 'Send Test Email: No answer from [server] on port [n].'; Do = 'A firewall blocks port 587 on the main server. Ask the IT person to allow smtp.gmail.com port 587, or go on and test later in Settings.'; File = 'v2\internal\setup\check.go'; Src = 'No answer from %s on port %d.' },
    @{ See = 'Send Test Email: AAM Backup did not send the email ([reason]).'; Do = 'Check the e-mail boxes against AAM Cloud values.txt and the internet. Test again.'; File = 'v2\internal\setup\check.go'; Src = 'AAM Backup did not send the email (%s).' },
    # Test NAS
    @{ See = 'Test NAS: The NAS path [path] is not correct'; Do = 'Type it as \\NASNAME\share, as in AAM NAS values.txt (NAS Path).'; File = 'v2\internal\setup\check.go'; Src = 'The NAS path %s is not correct' },
    @{ See = 'Test NAS: This path is on the main server. The backup must go to another computer'; Do = 'The NAS Path names this server. Use the NAS PC name from AAM NAS values.txt.'; File = 'v2\internal\setup\check.go'; Src = 'This path is on the main server. The backup must go to another computer' },
    @{ See = 'Test NAS: The NAS did not accept the user name or password.'; Do = 'NAS User is NASNAME\aambackup (from AAM NAS values.txt). Type the password again. Forgotten: run the NAS file again and answer Y to "The user aambackup exists. Change the password?".'; File = 'v2\internal\setup\check.go'; Src = 'The NAS did not accept the user name or password.' },
    @{ See = 'Test NAS: Windows is already connected to this NAS with another user.'; Do = 'Close the open folders on the NAS, or restart the main server. Then test again.'; File = 'v2\internal\setup\check.go'; Src = 'Windows is already connected to this NAS with another user.' },
    @{ See = 'Test NAS: AAM Backup did not find the NAS [name] on the network.'; Do = 'NAS PC on and cabled? Try the NAS IP Address from AAM NAS values.txt: \\[IP]\share. Port 445 is open only for the main server IP typed in the NAS file: if that was wrong, run the NAS file again.'; File = 'v2\internal\setup\check.go'; Src = 'AAM Backup did not find the NAS %s on the network.' },
    @{ See = 'Test NAS: The NAS answers, but has no share named [share].'; Do = 'Use the NAS Path the NAS file printed (AAM NAS values.txt).'; File = 'v2\internal\setup\check.go'; Src = 'The NAS answers, but has no share named %s.' },
    @{ See = 'Test NAS: The NAS could not be reached with this login.'; Do = 'Check NAS Path and NAS User against AAM NAS values.txt. Run the NAS file again if the values file is missing.'; File = 'v2\internal\setup\check.go'; Src = 'The NAS could not be reached with this login.' },
    @{ See = 'Test NAS: The login works, but this user cannot write to [path]'; Do = 'Run the NAS file again on the NAS PC: it sets the folder rights again.'; File = 'v2\internal\setup\check.go'; Src = 'The login works, but this user cannot write to %s' },
    @{ See = 'Test NAS: The login works, but AAM Backup could not write and read a test file in [path]'; Do = 'Check that the folder exists and the NAS disk has free space. Run the NAS file again.'; File = 'v2\internal\setup\check.go'; Src = 'The login works, but AAM Backup could not write and read a test file in %s' },
    # Test Wake-Up and Test Shutdown
    @{ See = 'Test Wake-Up: The MAC address is not correct'; Do = 'Type it as XX:XX:XX:XX:XX:XX, from AAM NAS values.txt (NAS MAC Address).'; File = 'v2\internal\setup\check.go'; Src = 'The MAC address is not correct' },
    @{ See = 'Test Wake-Up: AAM Backup could not send the wake-up message'; Do = 'Check NAS Broadcast Address (AAM NAS values.txt).'; File = 'v2\internal\setup\check.go'; Src = 'AAM Backup could not send the wake-up message' },
    @{ See = 'Test Wake-Up: Warning. The NAS is already on, so this test cannot show that Wake-on-LAN works'; Do = 'Shut down the NAS PC (Start, Shut down), wait one minute, press Test Wake-Up again.'; File = 'v2\internal\setup\check.go'; Src = 'The NAS is already on, so this test cannot show that Wake-on-LAN works' },
    @{ See = 'Test Wake-Up: The NAS did not answer in 3 minutes.'; Do = 'Wake-on-LAN must be on in the BIOS and in the network card of the NAS (the NAS file printed the steps), the NAS on a cable in the same network. Or clear Wake-on-LAN and skip.'; File = 'v2\installer\aam.iss'; Src = 'The NAS did not answer in 3 minutes.' },
    @{ See = 'Test Shutdown: The NAS did not accept the turn-off command'; Do = 'Run the NAS file again and answer Y to the remote shutdown question. Or clear "Shut The NAS Down After Its Backup".'; File = 'v2\internal\setup\check.go'; Src = 'The NAS did not accept the turn-off command' },
    @{ See = 'Test Shutdown: The NAS accepted the shutdown command but still answered after 3 minutes.'; Do = 'Clear the tick "Shut The NAS Down After Its Backup" on the NAS page.'; File = 'v2\installer\aam.iss'; Src = 'The NAS accepted the shutdown command but still answered after 3 minutes.' }
)

# NAS placeholders. !NETFIX! is the long, Windows-specific fix of a Public network: the window prints the right one.
$NasVars = [ordered]@{
    '!VMAJ!.!VMIN!' = '[version]'; '!U!' = '[user]'; '!S!' = '[share]'; '!F!' = '[folder]'; '!PNAME!' = '[Windows name]'
    '!WANTNAME!' = '[the right NAS file]'; '!UFULL!' = '[PC\user]'; '!VALUES!' = '[values file]'
    '!RULE2!' = 'AAM Backup NAS Shutdown RPC-EP-In'; '!RULE3!' = 'AAM Backup NAS Shutdown RPC-In'
    '!NETFIX!' = 'Change the network to Private (Windows 10 and 11: Settings, Network and Internet, the connection, Network profile: Private; Windows 7 and Server 2008: Network and Sharing Center, click Public network, choose Work network; Server 2012 to 2022: the window prints the Set-NetConnectionProfile command).'
}

function Get-NasFailRows([string]$CmdText) {
    $rows = New-Object Collections.Generic.List[object]
    $seen = @{}
    # the two checks at the very top (echo lines, before the subroutines exist)
    foreach ($m in [regex]::Matches($CmdText, '(?m)^\s*echo \[FAILED\] (.+?)\r?\n\s*echo\s+Fix: (.+?)\r?$')) {
        if ($m.Groups[1].Value -match '%~') { continue } # the :fail and :stopearly subroutines themselves
        $rows.Add(@{ See = $m.Groups[1].Value.Trim(); Do = $m.Groups[2].Value.Trim() })
    }
    foreach ($m in [regex]::Matches($CmdText, 'call :(?:fail|stopearly) "([^"]*)" "([^"]*)"')) {
        $see = $m.Groups[1].Value; $do = $m.Groups[2].Value
        foreach ($k in $NasVars.Keys) { $see = $see.Replace($k, $NasVars[$k]); $do = $do.Replace($k, $NasVars[$k]) }
        if ($see -match '![A-Z0-9_]+!' -or $do -match '![A-Z0-9_]+!') { throw "make_problem_card: a NAS variable has no placeholder: $see / $do" }
        if ($seen.ContainsKey($see)) { continue }
        $seen[$see] = $true
        $rows.Add(@{ See = $see; Do = $do })
    }
    return , $rows
}

function Get-CloudProblemRows([string[]]$Markdown) {
    $rows = New-Object Collections.Generic.List[object]
    foreach ($l in $Markdown) {
        if ($l -notmatch '^\| ' -or $l -match '^\| What happens' -or $l -match '^\|---') { continue }
        $c = $l.Trim().Trim('|').Split('|') | ForEach-Object { $_.Trim() }
        if ($c.Count -ne 3) { throw "make_problem_card: unexpected row of -problems: $l" }
        $rows.Add(@{ See = $c[0]; Do = $c[2] })
    }
    if ($rows.Count -lt 10) { throw "make_problem_card: the Cloud Setup problem table has only $($rows.Count) rows" }
    return , $rows
}

function Format-Rows($rows) {
    $cell = { param($t) ($t -replace '\|', '\|').Trim() }
    $o = "| You see | Do this |`n|---|---|`n"
    foreach ($r in $rows) { $o += "| " + (& $cell $r.See) + " | " + (& $cell $r.Do) + " |`n" }
    return $o
}

function Get-SiteProblemCard([string]$Root, [string[]]$CloudProblems) {
    $nas = Get-NasFailRows (Get-Content -Raw -Path (Join-Path $Root "v2\installer\tools\nas\nas_common.cmd"))
    $cloud = Get-CloudProblemRows $CloudProblems
    $md = @"
# If Something Goes Wrong On Site

Print this page and keep it with the kit. It works offline. Find the text you see on the screen, then do what the second column says. Every tool also prints its own fix line: read the last lines on the screen first. A name in [brackets] is filled in by the program.

The rows are made from the programs themselves (``tools\support_kit\make_problem_card.ps1``), so the texts are the texts on the screen. Do not edit this file by hand: run that script.

**Before anything else:** run ``0 - CHECK THIS KIT.cmd`` in the kit folder. It must end with KIT IS READY. If a tool stops and nothing here helps: write down the exact text (or take a photo of the screen), finish the steps that do not depend on it, and fix it from the office. Never guess with a client's Google account, NAS or server.

## 1. AAM Cloud Setup

The tool's own table of known problems (``AAMCloudSetup.exe -problems``):

$(Format-Rows $cloud)
Other texts of Cloud Setup and of the kit check:

$(Format-Rows $CloudExtra)
## 2. The NAS file (on the NAS PC)

Every [FAILED] line of the NAS files. After a fix, run the same NAS file again: it is safe to run again.

$(Format-Rows $nas)
## 3. The installer: test buttons and Checks Before Install

The installer shows "Failed." and then the text below, with its own fix. A failed test does not stop the install, but fix it before you leave the site.

$(Format-Rows $Installer)
"@
    return ($md -replace "`r`n", "`n").TrimEnd() + "`n"
}

if ($MyInvocation.InvocationName -eq '.') { return } # dot-sourced by the test: only the functions and tables

if ($CloudSetupExe) {
    $prob = & $CloudSetupExe -problems
    if ($LASTEXITCODE -ne 0) { throw "AAMCloudSetup.exe -problems failed" }
} else {
    $prob = & go -C (Join-Path $root "tools\cloudsetup") run . -problems
    if ($LASTEXITCODE -ne 0) { throw "go run . -problems failed" }
}
$card = Get-SiteProblemCard $root $prob
if ($Check) {
    $old = if (Test-Path $Out) { (Get-Content -Raw -Encoding UTF8 -Path $Out) -replace "`r`n", "`n" } else { "" }
    if ($old -ne $card) {
        Write-Output "SITE_PROBLEM_CARD.md is not what the sources make. Run tools\support_kit\make_problem_card.ps1 and commit the card."
        exit 1
    }
    Write-Output "SITE_PROBLEM_CARD.md is up to date."
    exit 0
}
[IO.File]::WriteAllText($Out, $card, (New-Object Text.UTF8Encoding($false)))
Write-Output "Wrote $Out"
