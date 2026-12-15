; AAM Backup Inno Setup 6.x installer (spec 30, P110).
; One Windows x64 installer for aam.exe, rclone.exe and THIRD_PARTY_LICENSES.txt.
;
; First install: a short wizard collects the answers keys of RUNBOOK s6, writes them to an answers JSON file in
; a folder only Administrators and SYSTEM can open, runs `aam.exe install --answers <file> --quiet`, deletes the
; folder (aam.exe also zeroes and deletes the file on read), and shows the install report. The report (no
; secrets) is kept as %ProgramData%\AAM\install-report-<time>.txt.
; Three modes, told apart in InitializeSetup (2.1 B2):
;   First install     no config.toml: the wizard pages show.
;   Upgrade           config.toml exists and the program is installed: no pages (below).
;   Reinstall on kept data   config.toml exists and the program is gone (uninstall --keep-data): files go to {app},
;                     one page says the earlier settings and history are kept, then `aam.exe install --quiet` with
;                     no answers re-creates the service, the task and the firewall rule.
; Upgrade (config.toml exists, program installed): no wizard pages. The new files go to a staging folder under {tmp}, and the
; NEW aam.exe in that staging folder runs `install --upgrade --new-bin <staging> --bin-dir {app}`: it stops the
; service, keeps the old binaries as *.prev, copies the new ones into {app}, starts the service and checks that it
; stays running (otherwise it puts the old ones back); the settings are kept.
; Silent first install: AAMBackupSetup-<ver>.exe /VERYSILENT /ANSWERS=<absolute path of an answers file>.
;
; Build with tools\build.ps1 -Installer (it passes MyAppVersion and DistDir).
;
; Every answers key below is written through JAddStr/JAddStrOpt/JAddArr/JAddBool/JAddInt with a literal key name;
; v2/internal/setup/installer_keys_test.go checks those names against setup.Answers (unknown keys are refused).

#define MyAppName "AAM Backup"
#ifndef MyAppVersion
  #define MyAppVersion "2.0.0"
#endif
#ifndef DistDir
  #define DistDir AddBackslash(SourcePath) + "..\..\dist"
#endif
#define RcloneExe AddBackslash(SourcePath) + "..\third_party\rclone\v1.76.1\rclone.exe"
#define MyAppPublisher "Innovizta Technologies"
#define MyAppExeName "aam.exe"
; Minimum dashboard password length (password.PasswordMinLength).
#define MinPasswordLength 10

[Setup]
AppId={{8D6E4A7B-4F7A-4A56-9E2E-1B3C5D7E9F01}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\AAM Backup
; auto: a first install shows the folder page (the person can choose the folder); a later run of this setup
; finds the earlier install (same AppId) and does not ask again. An upgrade always keeps the folder the service uses.
DisableDirPage=auto
UsePreviousAppDir=yes
DisableWelcomePage=no
; Windows 10 1607 and Windows Server 2016 are the oldest systems the Go program supports (Go 1.27 needs them).
MinVersion=10.0.14393
DisableProgramGroupPage=yes
DefaultGroupName={#MyAppName}
#ifdef PrefillTest
; Test build only (tools\installer_prefill_test.ps1): no administrator question, so a harness can run it. Never shipped.
PrivilegesRequired=lowest
#else
PrivilegesRequired=admin
#endif
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputBaseFilename=AAMBackupSetup-{#MyAppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
InfoBeforeFile=before_you_start.txt
UninstallDisplayIcon={app}\{#MyAppExeName}
SetupLogging=yes
ShowLanguageDialog=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Messages]
WelcomeLabel1=Welcome To AAM Backup Setup
WelcomeLabel2=This setup installs [name/ver] on this main server.%n%nAAM Backup copies the source folder to the NAS and to the cloud. Setup asks a few questions. You can press Next on every page and change every answer later in Settings on the dashboard.%n%nClose other programs before you continue.
WizardInfoBefore=Before You Start
InfoBeforeLabel=Read what you need. Then press Next.
InfoBeforeClickLabel=When you are ready, press Next.
WizardSelectDir=Install Folder
SelectDirDesc=Where does setup put the program files?
SelectDirLabel3=Setup puts the program files in this folder. The settings and the history stay in ProgramData\AAM, not in this folder.
SelectDirBrowseLabel=To continue, press Next. To choose a different folder, press Browse.
WizardReady=Ready To Install
ReadyLabel1=Setup is ready to install AAM Backup on this main server.
ReadyLabel2a=Read the list. To change an answer, press Back. To install, press Install.
ReadyLabel2b=To install, press Install.
FinishedHeadingLabel=AAM Backup Setup Is Complete
FinishedLabelNoIcons=Setup is complete. Read the report on the previous page.
FinishedLabel=Setup is complete. Read the report on the previous page.
ClickFinish=Press Finish to close setup.

[Files]
; First install: straight into {app}.
Source: "{#DistDir}\aam.exe"; DestDir: "{app}"; Flags: ignoreversion; Check: not IsUpgrade
Source: "{#RcloneExe}"; DestDir: "{app}"; Flags: ignoreversion; Check: not IsUpgrade
Source: "{#DistDir}\THIRD_PARTY_LICENSES.txt"; DestDir: "{app}"; Flags: ignoreversion skipifsourcedoesntexist; Check: not IsUpgrade
; Helper for a Windows PC that is the NAS: the person copies it to the NAS and runs it there as administrator.
; An explicit list (never a wildcard): a log or a values file in the source folder must not get into the installer.
Source: "tools\nas\NAS - Windows 10 and 11.cmd"; DestDir: "{app}\tools\nas"; Flags: ignoreversion
Source: "tools\nas\NAS - Windows 7 and 8.cmd"; DestDir: "{app}\tools\nas"; Flags: ignoreversion
Source: "tools\nas\NAS - Windows Server 2008 and 2008 R2.cmd"; DestDir: "{app}\tools\nas"; Flags: ignoreversion
Source: "tools\nas\NAS - Windows Server 2012 to 2022.cmd"; DestDir: "{app}\tools\nas"; Flags: ignoreversion
Source: "tools\nas\nas_common.cmd"; DestDir: "{app}\tools\nas"; Flags: ignoreversion
Source: "tools\nas\nas_net.vbs"; DestDir: "{app}\tools\nas"; Flags: ignoreversion
Source: "tools\nas\README - Which file do I run.txt"; DestDir: "{app}\tools\nas"; Flags: ignoreversion
; Upgrade: staged. The running service keeps {app}\aam.exe until `aam install --upgrade` swaps the files.
Source: "{#DistDir}\aam.exe"; DestDir: "{tmp}\aam-newbin"; Flags: ignoreversion; Check: IsUpgrade
Source: "{#RcloneExe}"; DestDir: "{tmp}\aam-newbin"; Flags: ignoreversion; Check: IsUpgrade
Source: "{#DistDir}\THIRD_PARTY_LICENSES.txt"; DestDir: "{tmp}\aam-newbin"; Flags: ignoreversion skipifsourcedoesntexist; Check: IsUpgrade
; The check page and the test buttons run `aam.exe check` before anything is installed. These two lines are only
; extracted (ExtractTemporaryFile) into {tmp}, side by side, because `aam check` finds rclone.exe next to aam.exe.
Source: "{#DistDir}\aam.exe"; Flags: dontcopy
Source: "{#RcloneExe}"; Flags: dontcopy

[InstallDelete]
; 2.1.1 and older shipped the NAS helper as one PowerShell script. 2.1.2 replaces it with the batch files in
; {app}\tools\nas (P301). An upgrade removes the old script, so nobody copies an old helper to the NAS.
Type: files; Name: "{app}\tools\nas_prepare_windows.ps1"

[Icons]
Name: "{group}\Restore AAM Backup"; Filename: "{app}\{#MyAppExeName}"; Parameters: "restore"
Name: "{group}\Uninstall {#MyAppName}"; Filename: "{uninstallexe}"

[Run]
; The finish page offers to open the dashboard. The dashboard uses its own certificate, so the browser shows a warning
; the first time: choose Advanced, then continue to the site.
Filename: "{code:DashboardUrl}"; Description: "Open The Dashboard"; Flags: postinstall shellexec skipifsilent nowait; Check: DashboardOffer

[UninstallRun]
Filename: "{app}\{#MyAppExeName}"; Parameters: "uninstall --keep-data"; Flags: runhidden waituntilterminated; RunOnceId: "AamUninstall"

[UninstallDelete]
; Files that an upgrade or a rollback made in the program folder are not in the install log, so the uninstaller
; does not know them. Without this the folder stays and the next setup asks "folder already exists".
; This list names only files in {app}. The data folder (ProgramData\AAM) is not touched.
Type: files; Name: "{app}\*.prev"
Type: files; Name: "{app}\*.new-discard"
Type: files; Name: "{app}\*.prev.*"
Type: files; Name: "{app}\*.new"
Type: files; Name: "{app}\*.old"
Type: filesandordirs; Name: "{app}\tools"
Type: dirifempty; Name: "{app}"

[Code]
// Windows' own millisecond clock, for the 3-minute waits of the NAS tests (a system call, nothing is shipped).
function GetTickCount(): Cardinal;
external 'GetTickCount@kernel32.dll stdcall';

var
  InstallGood: Boolean;     // aam.exe install ended with exit code 0 (the finish page offers the dashboard)
  InstallNoService: Boolean; // aam.exe install failed and no Windows service exists: AAM Backup is not installed
  FailedStepName: String;   // the first step line of the aam.exe report that says "failed" (for the report head)
  UpgradeMode: Boolean;     // config.toml exists and the program is installed (mode 2, upgrade)
  KeptMode: Boolean;        // config.toml exists and the program is gone (mode 3, reinstall on kept data)
  AnswersParam: String;     // /ANSWERS=<file>: a ready answers file, no wizard pages
  AnswersDir: String;       // folder holding the answers file we wrote; deleted after use

  KeptPage: TOutputMsgWizardPage;
  FirmPage: TInputQueryWizardPage;
  SourcePage: TInputDirWizardPage;
  ModePage: TInputOptionWizardPage;
  KeyPage: TInputFileWizardPage;
  ProxyPage: TInputQueryWizardPage;
  MailSrvPage: TWizardPage;
  ProviderBox: TNewComboBox;
  HostEdit: TNewEdit;
  PortBox: TNewComboBox;
  MailPage: TInputQueryWizardPage;
  PortPage: TInputQueryWizardPage;
  RecipPage: TInputQueryWizardPage;
  DashPage: TInputQueryWizardPage;
  UserPage: TInputQueryWizardPage;
  TimesPage: TInputQueryWizardPage;   // P291: Backup Times (cloud and NAS time and time limit)
  WindowPage: TInputQueryWizardPage;  // P291: Night Window And Reports
  WeeklyBox: TNewCheckBox;
  NasHelpBtn: TNewButton;
  MonthlyBox: TNewCheckBox;
  NasPage: TInputQueryWizardPage;
  NasShutdownBox: TNewCheckBox;
  WakePage: TInputQueryWizardPage;
  ReportPage: TOutputMsgMemoWizardPage;

  // Z2: the check page, the test buttons and what they found (they go into the install report).
  CheckPage: TWizardPage;
  CheckMemo: TNewMemo;
  CheckSummary: TNewStaticText;
  CheckAgainBtn: TNewButton;
  CheckFailCount: Integer;  // FAIL rows of the last run of the check page; Next is blocked while it is above 0
  PreText: String;          // the rows of the last run, as they go into the report
  PreWarnFixes: String;     // "label: fix" lines of the WARN rows, one per line
  PreReason: String;        // why the checks could not run ('' when they ran)
  PreRan: Boolean;
  ToolsReady: Boolean;      // aam.exe and rclone.exe are extracted into {tmp}
  WaitPage: TOutputProgressWizardPage;
  WaitActive: Boolean;
  WaitCancelled: Boolean;
  GrowBy: Integer;          // how much taller the wizard must be for the test buttons
  ResLabel: array[0..4] of TNewStaticText;
  TestBtn: array[0..4] of TNewButton;
  SkipBtn: array[0..4] of TNewButton;
  WakeShutTick: TNewCheckBox;
  // The result of each test: NONE (not run), PASS, WARN, FAIL, NOTT (the check said not tested), SKIP, CANCEL,
  // STALE (the entered values changed after the test). RPrint is the fingerprint of the values that were tested.
  RState: array[0..4] of String;
  RMsg: array[0..4] of String;
  RFix: array[0..4] of String;
  RPrint: array[0..4] of String;

// ---------------------------------------------------------------- JSON
// The output is pure ASCII: anything outside 0x20..0x7E is written as \uXXXX (one per UTF-16 unit), so the
// ANSI file SaveStringToFile writes is valid UTF-8 JSON without a BOM.

function Hex4(V: Integer): String;
var
  I, D: Integer;
begin
  Result := '';
  for I := 1 to 4 do
  begin
    D := V mod 16;
    V := V div 16;
    Result := Copy('0123456789abcdef', D + 1, 1) + Result;
  end;
end;

function JsonQuote(const S: String): String;
var
  I, C: Integer;
begin
  Result := '"';
  for I := 1 to Length(S) do
  begin
    C := Ord(S[I]);
    if C = 34 then Result := Result + '\"'
    else if C = 92 then Result := Result + '\\'
    else if C = 8 then Result := Result + '\b'
    else if C = 9 then Result := Result + '\t'
    else if C = 10 then Result := Result + '\n'
    else if C = 12 then Result := Result + '\f'
    else if C = 13 then Result := Result + '\r'
    else if (C < 32) or (C > 126) then Result := Result + '\u' + Hex4(C)
    else Result := Result + S[I];
  end;
  Result := Result + '"';
end;

procedure JAddRaw(var J: String; const Key, RawValue: String);
begin
  if J <> '' then J := J + ',' + #13#10;
  J := J + '  ' + JsonQuote(Key) + ': ' + RawValue;
end;

procedure JAddStr(var J: String; const Key, Value: String);
begin
  JAddRaw(J, Key, JsonQuote(Value));
end;

// JAddStrOpt leaves the key out when the value is empty, so the program's default applies.
procedure JAddStrOpt(var J: String; const Key, Value: String);
begin
  if Value <> '' then JAddStr(J, Key, Value);
end;

procedure JAddInt(var J: String; const Key: String; Value: Integer);
begin
  JAddRaw(J, Key, IntToStr(Value));
end;

procedure JAddBool(var J: String; const Key: String; Value: Boolean);
begin
  if Value then JAddRaw(J, Key, 'true') else JAddRaw(J, Key, 'false');
end;

// SplitCount returns the number of non-empty items in a list separated by commas, semicolons or line breaks;
// Items gets them as a JSON array body.
function ListToJsonArray(const List: String; var Count: Integer): String;
var
  S, Item: String;
  P: Integer;
begin
  S := List;
  StringChangeEx(S, ';', ',', True);
  StringChangeEx(S, #13, ',', True);
  StringChangeEx(S, #10, ',', True);
  Result := '';
  Count := 0;
  while S <> '' do
  begin
    P := Pos(',', S);
    if P = 0 then
    begin
      Item := S;
      S := '';
    end else
    begin
      Item := Copy(S, 1, P - 1);
      S := Copy(S, P + 1, Length(S));
    end;
    Item := Trim(Item);
    if Item <> '' then
    begin
      if Result <> '' then Result := Result + ', ';
      Result := Result + JsonQuote(Item);
      Count := Count + 1;
    end;
  end;
  Result := '[' + Result + ']';
end;

// JAddArr leaves the key out when the list is empty.
procedure JAddArr(var J: String; const Key, List: String);
var
  N: Integer;
  A: String;
begin
  A := ListToJsonArray(List, N);
  if N > 0 then JAddRaw(J, Key, A);
end;

function ListCount(const List: String): Integer;
begin
  ListToJsonArray(List, Result);
end;

// ---------------------------------------------------------------- value checks
// One function per kind of value. Each XxxProblem function returns '' when the value is good, or one plain
// sentence that says what is wrong and how to fix it. The mirror rules are in v2/internal/config/validate.go;
// `aam install` checks them again, so a rule here that is too loose only costs a message later.

function IsDigitC(C: Integer): Boolean;  begin Result := (C >= 48) and (C <= 57); end;
function IsLowerC(C: Integer): Boolean;  begin Result := (C >= 97) and (C <= 122); end;
function IsUpperC(C: Integer): Boolean;  begin Result := (C >= 65) and (C <= 90); end;
function IsHexC(C: Integer): Boolean;
begin
  Result := IsDigitC(C) or ((C >= 97) and (C <= 102)) or ((C >= 65) and (C <= 70));
end;

function AllDigits(const S: String): Boolean;
var
  I: Integer;
begin
  Result := S <> '';
  for I := 1 to Length(S) do
    if not IsDigitC(Ord(S[I])) then Result := False;
end;

function HasControlChar(const S: String): Boolean;
var
  I: Integer;
begin
  Result := False;
  for I := 1 to Length(S) do
    if Ord(S[I]) < 32 then Result := True;
end;

// ParsePortText returns the port 1..65535 written in plain digits (no sign, no leading zero), or -1.
function ParsePortText(const S: String): Integer;
var
  V: Integer;
begin
  Result := -1;
  if (S = '') or (Length(S) > 5) or (not AllDigits(S)) then Exit;
  if S[1] = '0' then Exit;
  V := StrToInt(S);
  if (V >= 1) and (V <= 65535) then Result := V;
end;

// ValidHostName: letters, digits, dots and dashes; no label starts or ends with a dash; no empty label.
function ValidHostName(const H: String): Boolean;
var
  I, C, N: Integer;
begin
  Result := False;
  N := Length(H);
  if (N = 0) or (N > 253) then Exit;
  if (H[1] = '.') or (H[1] = '-') or (H[N] = '.') or (H[N] = '-') then Exit;
  for I := 1 to N do
  begin
    C := Ord(H[I]);
    if not (IsLowerC(C) or IsUpperC(C) or IsDigitC(C) or (C = 45) or (C = 46)) then Exit;
    if C = 46 then
      if (H[I - 1] = '-') or (H[I + 1] = '-') or (H[I + 1] = '.') then Exit;
  end;
  Result := True;
end;

function IsIPv4(const S: String): Boolean;
var
  Rest, Part: String;
  P, N, V: Integer;
begin
  Result := False;
  Rest := S;
  N := 0;
  while True do
  begin
    P := Pos('.', Rest);
    if P = 0 then
    begin
      Part := Rest;
      Rest := '';
    end else
    begin
      Part := Copy(Rest, 1, P - 1);
      Rest := Copy(Rest, P + 1, Length(Rest));
    end;
    if (Length(Part) > 3) or (not AllDigits(Part)) then Exit;
    V := StrToInt(Part);
    if V > 255 then Exit;
    N := N + 1;
    if P = 0 then Break;
  end;
  Result := N = 4;
end;

function ValidEmail(const A: String): Boolean;
var
  I, C, At, Cnt: Integer;
begin
  Result := False;
  if (A = '') or (Length(A) > 254) then Exit;
  At := 0;
  Cnt := 0;
  for I := 1 to Length(A) do
  begin
    C := Ord(A[I]);
    if (C <= 32) or (C > 126) or (C = 34) or (C = 40) or (C = 41) or (C = 44) or (C = 59) or (C = 60) or
       (C = 62) or (C = 92) then Exit;
    if C = 64 then
    begin
      Cnt := Cnt + 1;
      At := I;
    end;
  end;
  if (Cnt <> 1) or (At < 2) then Exit;
  Result := (Pos('.', Copy(A, At + 1, Length(A))) > 0) and ValidHostName(Copy(A, At + 1, Length(A)));
end;

// FirstBadAddress returns the first item of a list (commas, semicolons or line breaks) that is not an address.
function FirstBadAddress(const List: String): String;
var
  S, Item: String;
  P: Integer;
begin
  Result := '';
  S := List;
  StringChangeEx(S, ';', ',', True);
  StringChangeEx(S, #13, ',', True);
  StringChangeEx(S, #10, ',', True);
  while S <> '' do
  begin
    P := Pos(',', S);
    if P = 0 then
    begin
      Item := S;
      S := '';
    end else
    begin
      Item := Copy(S, 1, P - 1);
      S := Copy(S, P + 1, Length(S));
    end;
    Item := Trim(Item);
    if (Item <> '') and (not ValidEmail(Item)) then
    begin
      Result := Item;
      Exit;
    end;
  end;
end;

function BucketProblem(const B: String): String;
var
  I, C, N: Integer;
  Bad: Boolean;
begin
  Result := '';
  if B = '' then
  begin
    Result := 'Enter the cloud storage name. AAM Cloud Setup shows it at the end. In the Google Cloud console, Google calls it a bucket.';
    Exit;
  end;
  N := Length(B);
  Bad := (N < 3) or (N > 63) or (Pos('..', B) > 0) or IsIPv4(B);
  if not Bad then
  begin
    for I := 1 to N do
    begin
      C := Ord(B[I]);
      if not (IsLowerC(C) or IsDigitC(C) or (C = 45) or (C = 46) or (C = 95)) then Bad := True;
    end;
    if not (IsLowerC(Ord(B[1])) or IsDigitC(Ord(B[1]))) then Bad := True;
    if not (IsLowerC(Ord(B[N])) or IsDigitC(Ord(B[N]))) then Bad := True;
  end;
  if Bad then
    Result := 'The cloud storage name "' + B + '" is not valid. The name has 3 to 63 characters. It can have small letters, digits, ' +
      'dashes, dots and underscores. It cannot have spaces or capital letters. It must start and end with a letter or a digit. ' +
      'Copy the name from the Google Cloud console.';
end;

function PrefixProblem(const P: String): String;
begin
  Result := '';
  if P = '' then Exit;
  if (Length(P) > 200) or HasControlChar(P) or (Pos('\', P) > 0) or (Copy(P, 1, 1) = '/') or
     (Copy(P, Length(P), 1) = '/') or (Pos('/../', '/' + P + '/') > 0) or (Pos('//', P) > 0) then
    Result := 'The folder in the cloud storage "' + P + '" is not valid. Type it like backups/client1. Use forward slashes only. ' +
      'Do not put a slash at the start or at the end. Do not use "..". Use 200 characters at most. To use the top level, leave it empty.';
end;

function SourceProblem(const P: String): String;
var
  C: Integer;
begin
  Result := '';
  if P = '' then
  begin
    Result := 'Choose the source folder. Press Browse and choose the folder or drive that has the data.';
    Exit;
  end;
  C := 0;
  if Length(P) >= 1 then C := Ord(P[1]);
  if (Copy(P, 1, 2) = '\\') or (Pos('/', P) > 0) or (Pos('\..\', P + '\') > 0) or HasControlChar(P) or
     (Length(P) < 3) or (Copy(P, 2, 2) <> ':\') or not (IsLowerC(C) or IsUpperC(C)) then
  begin
    Result := 'The source must be a folder or drive on the main server, for example E:\ or E:\Data. It cannot be a network path ' +
      '(\\server\share). Press Browse and choose the folder.';
    Exit;
  end;
  if not DirExists(P) then
    Result := 'The folder ' + P + ' does not exist, or it is a file. Press Browse and choose an existing folder.';
end;

function KeyProblem(const F: String): String;
var
  Data: AnsiString;
  Size: Integer;
begin
  Result := '';
  if F = '' then
  begin
    Result := 'Choose the Google Cloud key file. Press Browse and choose the .json file from the Google Cloud console.';
    Exit;
  end;
  if not FileExists(F) then
  begin
    Result := 'The key file ' + F + ' does not exist. Press Browse and choose the .json file from the Google Cloud console.';
    Exit;
  end;
  if FileSize(F, Size) and (Size > 262144) then
  begin
    Result := 'This file is too big for a Google Cloud key file. Choose the small .json file of the service account.';
    Exit;
  end;
  if not LoadStringFromFile(F, Data) then
  begin
    Result := 'Setup cannot read the key file. Close the file in all other programs. Make sure that you have the right to open it. Then try again.';
    Exit;
  end;
  if (Pos('"client_email"', String(Data)) = 0) or (Pos('"private_key"', String(Data)) = 0) then
    Result := 'This is not a Google service account key file (JSON). Download the key again from the Google Cloud ' +
      'console. Use: IAM, Service accounts, Keys, Add key, JSON.';
end;

function ProxyProblem(const P: String): String;
var
  R, Host, PortText: String;
  I, C, Colon: Integer;
  Bad: Boolean;
begin
  Result := '';
  if P = '' then Exit;
  Bad := Lowercase(Copy(P, 1, 7)) <> 'http://';
  Colon := 0;
  if not Bad then
  begin
    R := Copy(P, 8, Length(P));
    for I := 1 to Length(R) do
    begin
      C := Ord(R[I]);
      if (C <= 32) or (C = 64) or (C = 47) or (C = 92) or (C = 63) or (C = 35) then Bad := True;
      if C = 58 then
      begin
        if Colon <> 0 then Bad := True;
        Colon := I;
      end;
    end;
    if Colon < 2 then Bad := True;
  end;
  if not Bad then
  begin
    Host := Copy(R, 1, Colon - 1);
    PortText := Copy(R, Colon + 1, Length(R));
    if (not ValidHostName(Host)) or (ParsePortText(PortText) < 0) then Bad := True;
  end;
  if Bad then
    Result := 'Write the proxy as http://host:port, for example http://proxy.office.local:3128. The port is a number ' +
      'from 1 to 65535. Do not add a user name, a password or a path. If the main server connects to the internet directly, leave the proxy empty.';
end;

function NasPathProblem(const P: String): String;
var
  Rest, Part: String;
  I, N, Q: Integer;
begin
  Result := '';
  if P = '' then Exit;
  if Copy(P, 1, 2) <> '\\' then
  begin
    Result := 'The NAS path must start with two backslashes, like \\nas\share\backup (server, share, then the folder).';
    Exit;
  end;
  Rest := Copy(P, 3, Length(P));
  N := 0;
  while True do
  begin
    Q := Pos('\', Rest);
    if Q = 0 then
    begin
      Part := Rest;
      Rest := '';
    end else
    begin
      Part := Copy(Rest, 1, Q - 1);
      Rest := Copy(Rest, Q + 1, Length(Rest));
    end;
    N := N + 1;
    if Part = '' then
    begin
      Result := 'The NAS path has an empty part. Type it like \\nas\share\backup. Use one backslash between the parts. Do not put a backslash at the end.';
      Exit;
    end;
    for I := 1 to Length(Part) do
      if (Pos(Part[I], '/:*?"<>|') > 0) or (Ord(Part[I]) < 32) then
      begin
        Result := 'The NAS path has a character that a Windows share name cannot have (/ : * ? " < > |). Check the path.';
        Exit;
      end;
    if Q = 0 then Break;
  end;
  if N < 2 then
    Result := 'The NAS path needs the server and the share, like \\nas\share\backup. The share name is missing.';
end;

// NasUserProblem mirrors the config rule: user (none of \ @ / : * ? " < > |) or DOMAIN\user (one backslash).
function NasUserProblem(const U: String): Boolean;
var
  I, Q: Integer;
begin
  Result := Length(U) > 104;
  Q := Pos('\', U);
  if Q > 0 then
  begin
    if (Q = 1) or (Q = Length(U)) or (Pos('\', Copy(U, Q + 1, Length(U))) > 0) then Result := True;
  end else
    for I := 1 to Length(U) do
      if Pos(U[I], '@/:*?"<>|') > 0 then Result := True;
end;

function MacProblem(const M: String): String;
var
  I, C: Integer;
  Sep: String;
  Bad: Boolean;
  Norm: String;
begin
  Result := '';
  if M = '' then Exit;
  Bad := Length(M) <> 17;
  if not Bad then
  begin
    Sep := Copy(M, 3, 1);
    if (Sep <> ':') and (Sep <> '-') then Bad := True;
    for I := 1 to 17 do
    begin
      C := Ord(M[I]);
      if (I mod 3) = 0 then
      begin
        if Copy(M, I, 1) <> Sep then Bad := True;
      end else if not IsHexC(C) then Bad := True;
    end;
  end;
  if not Bad then
  begin
    Norm := Uppercase(M);
    StringChangeEx(Norm, '-', ':', True);
    if (Norm = '00:00:00:00:00:00') or (Norm = 'FF:FF:FF:FF:FF:FF') then Bad := True;
  end;
  if Bad then
    Result := 'The MAC address has six pairs of characters. Use the digits 0 to 9 and the letters A to F, for example 00:11:22:33:44:55. ' +
      'The label of the NAS or the network settings of the NAS show it. It cannot be all zeros or all F.';
end;

function BroadcastProblem(const B: String): String;
begin
  Result := '';
  if B = '' then Exit;
  if not IsIPv4(B) then
    Result := 'The broadcast address has four numbers from 0 to 255 with dots between them, for example 192.168.1.255. ' +
      'It is the last address of the network of the NAS.';
end;

// ---------------------------------------------------------------- wizard values

// ---- Path cleaning (P314), the same rules as config.Clean*Path in the program (pathclean.go): a typed or
// pasted path with or without a closing slash, with forward slashes, with the quotes of Explorer's "Copy as
// path", or a NAS path without its two backslashes, is taken in its one valid form. A value that is valid
// already is not changed. Nothing is guessed: "..", a drive path in the NAS field and bad characters stay, and
// the page checks refuse them with their text.

// TrimQuotes removes the spaces around S and one pair of double quotes around it.
function TrimQuotes(const S: String): String;
begin
  Result := Trim(S);
  if (Length(Result) >= 2) and (Result[1] = '"') and (Result[Length(Result)] = '"') then
    Result := Trim(Copy(Result, 2, Length(Result) - 2));
end;

// JoinParts splits S at \ and / and joins the non-empty parts with Sep: doubled and closing slashes go.
function JoinParts(const S, Sep: String): String;
var
  I: Integer;
  Part: String;
begin
  Result := '';
  Part := '';
  for I := 1 to Length(S) + 1 do
  begin
    if (I > Length(S)) or (S[I] = '\') or (S[I] = '/') then
    begin
      if Part <> '' then
      begin
        if Result <> '' then Result := Result + Sep;
        Result := Result + Part;
      end;
      Part := '';
    end else
      Part := Part + S[I];
  end;
end;

// CleanSourcePath: E:/Data/, "E:\Data\", E: become E:\Data or E:\. A path that is valid already (E:\\Data too) stays.
function CleanSourcePath(const Raw: String): String;
var
  C: Integer;
begin
  Result := TrimQuotes(Raw);
  if (Length(Result) < 2) or (Result[2] <> ':') then Exit;
  C := Ord(Result[1]);
  if not (IsLowerC(C) or IsUpperC(C)) then Exit;
  if (Length(Result) > 2) and (Result[3] <> '\') and (Result[3] <> '/') then Exit; // E:Data: refused, not guessed
  if (Length(Result) >= 3) and (Pos('/', Result) = 0) and
     ((Length(Result) = 3) or (Result[Length(Result)] <> '\')) then Exit; // valid already
  Result := Copy(Result, 1, 2) + '\' + JoinParts(Copy(Result, 3, Length(Result)), '\');
end;

// CleanNasPath: //nas/share/, "\\nas\share\", \nas\share and nas\share become \\nas\share. E:\x stays E:\x.
function CleanNasPath(const Raw: String): String;
var
  J: String;
begin
  Result := TrimQuotes(Raw);
  if Result = '' then Exit;
  if (Length(Result) >= 2) and (Result[2] = ':') then Exit;
  J := JoinParts(Result, '\');
  if J <> '' then Result := '\\' + J;
end;

// CleanPrefix: /backups/client1/ and backups\client1 become backups/client1. A valid a//b stays (another folder).
function CleanPrefix(const Raw: String): String;
begin
  Result := Trim(Raw);
  if (Pos('\', Result) = 0) and (Copy(Result, 1, 1) <> '/') and (Copy(Result, Length(Result), 1) <> '/') then Exit;
  Result := JoinParts(Result, '/');
end;

function FirmName(): String;      begin Result := Trim(FirmPage.Values[0]); end;
function CloudBucket(): String;   begin Result := Trim(FirmPage.Values[1]); end;
function CloudPrefix(): String;   begin Result := CleanPrefix(FirmPage.Values[2]); end;
// The program wants E:\ for a drive and E:\Data (no closing backslash) for a folder.
function SourcePath(): String;    begin Result := CleanSourcePath(SourcePage.Values[0]); end;
function KeyFile(): String;       begin Result := TrimQuotes(KeyPage.Values[0]); end;
function ProxyText(): String;     begin Result := Trim(ProxyPage.Values[0]); end;
function SmtpHost(): String;      begin Result := Trim(HostEdit.Text); end;
function SmtpPortText(): String;  begin Result := Trim(PortBox.Text); end;
function SmtpUser(): String;      begin Result := Trim(MailPage.Values[0]); end;
function SmtpPassword(): String;  begin Result := MailPage.Values[1]; end;
function Sender(): String;        begin Result := Trim(MailPage.Values[2]); end;
function Alerts(): String;        begin Result := RecipPage.Values[0]; end;
function Reports(): String;       begin Result := RecipPage.Values[1]; end;
function AdminName(): String;     begin Result := Trim(DashPage.Values[0]); end;
function AdminPw(): String;       begin Result := DashPage.Values[1]; end;
function AdminPw2(): String;      begin Result := DashPage.Values[2]; end;
function ViewerPw(): String;      begin Result := UserPage.Values[0]; end;
function ViewerPw2(): String;     begin Result := UserPage.Values[1]; end;
function DashPortText(): String;  begin Result := Trim(PortPage.Values[0]); end;
function CloudTime(): String;     begin Result := Trim(TimesPage.Values[0]); end;
function CloudHoursText(): String; begin Result := Trim(TimesPage.Values[1]); end;
function NasTime(): String;       begin Result := Trim(TimesPage.Values[2]); end;
function NasHoursText(): String;  begin Result := Trim(TimesPage.Values[3]); end;
function WinStart(): String;      begin Result := Trim(WindowPage.Values[0]); end;
function WinEnd(): String;        begin Result := Trim(WindowPage.Values[1]); end;
function NasPath(): String;       begin Result := CleanNasPath(NasPage.Values[0]); end;
function NasUser(): String;       begin Result := Trim(NasPage.Values[1]); end;
function NasPassword(): String;   begin Result := NasPage.Values[2]; end;
function WakeMAC(): String;       begin Result := Trim(WakePage.Values[0]); end;
function WakeBroadcast(): String; begin Result := Trim(WakePage.Values[1]); end;

function IsGmailHost(): Boolean;
begin
  Result := Lowercase(SmtpHost()) = 'smtp.gmail.com';
end;

// SmtpPortValue is the typed port, or 587 when it cannot be read (NextButtonClick has refused that already).
function SmtpPortValue(): Integer;
begin
  Result := ParsePortText(SmtpPortText());
  if Result < 0 then Result := 587;
end;

// BuildAnswersJson writes the answers object (RUNBOOK s6). Schedules, hours, the night window and the
// time-limit nights are left out on purpose: the program's defaults apply (P193) and can be changed later in the
// dashboard.
function BuildAnswersJson(): String;
var
  J, Listen: String;
begin
  J := '';
  JAddStr(J, 'firm_name', FirmName());
  if ModePage.Values[0] then
    JAddStr(J, 'source_mode', 'fy')
  else
    JAddStr(J, 'source_mode', 'whole_drive');
  JAddStr(J, 'source_path', SourcePath());
  JAddStr(J, 'cloud_bucket', CloudBucket());
  JAddStrOpt(J, 'cloud_prefix', CloudPrefix());
  JAddStr(J, 'gcs_key_file', KeyFile());
  JAddStrOpt(J, 'proxy', ProxyText());
  JAddStr(J, 'smtp_host', SmtpHost());
  JAddInt(J, 'smtp_port', SmtpPortValue());
  JAddStr(J, 'smtp_username', SmtpUser());
  JAddStr(J, 'smtp_password', SmtpPassword());
  JAddStrOpt(J, 'sender', Sender());
  JAddArr(J, 'alerts', Alerts());
  JAddArr(J, 'reports', Reports());
  JAddStr(J, 'admin_name', AdminName());
  JAddStr(J, 'admin_password', AdminPw());
  JAddStrOpt(J, 'viewer_password', ViewerPw());
  Listen := '';
  if DashPortText() <> '8443' then Listen := '0.0.0.0:' + DashPortText();
  JAddStrOpt(J, 'dashboard_listen', Listen);
  // P291: a key is written only when the value is not the program's default (P193), so a first install with the
  // defaults gives the same answers file, and the same config.toml, as before the page existed.
  if CloudTime() <> '23:00' then JAddStr(J, 'cloud_schedule', 'daily ' + CloudTime());
  if CloudHoursText() <> '7' then JAddInt(J, 'cloud_max_hours', StrToIntDef(CloudHoursText(), 7));
  if WinStart() <> '23:00' then JAddStr(J, 'window_start', WinStart());
  if WinEnd() <> '06:00' then JAddStr(J, 'window_end', WinEnd());
  if not WeeklyBox.Checked then JAddBool(J, 'weekly_report', False);
  if not MonthlyBox.Checked then JAddBool(J, 'monthly_report', False);
  if NasPath() <> '' then
  begin
    if NasTime() <> '23:00' then JAddStr(J, 'nas_schedule', 'daily ' + NasTime());
    if NasHoursText() <> '3' then JAddInt(J, 'nas_max_hours', StrToIntDef(NasHoursText(), 3));
    JAddStr(J, 'nas_path', NasPath());
    JAddStrOpt(J, 'nas_username', NasUser());
    JAddStrOpt(J, 'nas_password', NasPassword());
    JAddStrOpt(J, 'nas_wake_mac', WakeMAC());
    JAddStrOpt(J, 'nas_wake_broadcast', WakeBroadcast());
    JAddBool(J, 'nas_shutdown_after_backup', NasShutdownBox.Checked);
  end;
  Result := '{' + #13#10 + J + #13#10 + '}' + #13#10;
end;

// ---------------------------------------------------------------- setup start

function IsUpgrade(): Boolean;
begin
  Result := UpgradeMode;
end;

// ServiceImageFile returns the program file the AamBackup service points at, or '' when the service key or its
// ImagePath is absent. `aam.exe uninstall` removes the service, so after an uninstall this is ''.
function ServiceImageFile(): String;
var
  Img: String;
  P: Integer;
begin
  Result := '';
  if not RegQueryStringValue(HKLM, 'SYSTEM\CurrentControlSet\Services\AamBackup', 'ImagePath', Img) then Exit;
  Img := Trim(Img);
  if Copy(Img, 1, 1) = '"' then
  begin
    Img := Copy(Img, 2, Length(Img));
    P := Pos('"', Img);
    if P > 0 then Img := Copy(Img, 1, P - 1);
  end else
  begin
    P := Pos('.exe', Lowercase(Img));
    if P > 0 then Img := Copy(Img, 1, P + 3);
  end;
  Result := Img;
end;

// ProgramInstalled (B2): the service points at a program file that exists; when the service key is absent, the
// default install folder (DefaultDirName) is tested.
function ProgramInstalled(): Boolean;
var
  Img: String;
begin
  Img := ServiceImageFile();
  if Img <> '' then
    Result := FileExists(Img)
  else
    Result := FileExists(ExpandConstant('{autopf}\AAM Backup\{#MyAppExeName}'));
end;

function InitializeSetup(): Boolean;
var
  ConfigExists: Boolean;
begin
  Result := True;
  ConfigExists := FileExists(ExpandConstant('{commonappdata}\AAM\config.toml'));
  UpgradeMode := ConfigExists and ProgramInstalled();
  KeptMode := ConfigExists and (not UpgradeMode);
  AnswersParam := Trim(ExpandConstant('{param:ANSWERS|}'));
  AnswersDir := '';
  if ConfigExists then
  begin
    if AnswersParam <> '' then
    begin
      // The settings are kept; new answers on a machine that has them go to aam.exe directly.
      SuppressibleMsgBox('AAM Backup settings are on the main server. Setup keeps them and does not use /ANSWERS. ' +
        'To use an answers file, run this command as administrator:' + #13#10 +
        'aam.exe install --answers <file> --quiet' + #13#10 + #13#10 +
        'Setup did not change the answers file: ' + AnswersParam, mbCriticalError, MB_OK, IDOK);
      Result := False;
      Exit;
    end;
    if UpgradeMode then
      Log('Existing install found: upgrade, settings are kept.')
    else
      Log('Settings and history found but the program is not installed: reinstall on kept data, no answers.');
    Exit;
  end;
  if AnswersParam <> '' then
  begin
    AnswersParam := ExpandFileName(AnswersParam);
    if not FileExists(AnswersParam) then
    begin
      SuppressibleMsgBox('Setup did not find the answers file in /ANSWERS:' + #13#10 + AnswersParam,
        mbCriticalError, MB_OK, IDOK);
      Result := False;
    end;
    Exit;
  end;
  if WizardSilent() then
  begin
    SuppressibleMsgBox('A silent first install needs /ANSWERS=<answers file> (see RUNBOOK section 6).',
      mbCriticalError, MB_OK, IDOK);
    Result := False;
  end;
end;

// ---------------------------------------------------------------- pages

procedure ProviderChanged(Sender: TObject);
begin
  if ProviderBox.ItemIndex = 0 then
  begin
    HostEdit.Text := 'smtp.gmail.com';
    PortBox.Text := '587';
  end
  else if ProviderBox.ItemIndex = 1 then
  begin
    HostEdit.Text := 'smtp.office365.com';
    PortBox.Text := '587';
  end
  else if (Lowercase(HostEdit.Text) = 'smtp.gmail.com') or (Lowercase(HostEdit.Text) = 'smtp.office365.com') then
    HostEdit.Text := '';
  HostEdit.Enabled := ProviderBox.ItemIndex = 2;
  PortBox.Enabled := ProviderBox.ItemIndex = 2;
end;

procedure CreateMailServerPage(AfterID: Integer);
var
  L: TNewStaticText;
begin
  MailSrvPage := CreateCustomPage(AfterID, 'Email Server',
    'Which email server sends the alerts and reports?');

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.Caption := 'Email Service:';
  L.Top := 0;
  ProviderBox := TNewComboBox.Create(MailSrvPage);
  ProviderBox.Parent := MailSrvPage.Surface;
  ProviderBox.Style := csDropDownList;
  ProviderBox.Top := L.Top + L.Height + ScaleY(4);
  ProviderBox.Width := MailSrvPage.SurfaceWidth;
  ProviderBox.Items.Add('Gmail (smtp.gmail.com)');
  ProviderBox.Items.Add('Microsoft 365 (smtp.office365.com)');
  ProviderBox.Items.Add('Other email server');
  ProviderBox.OnChange := @ProviderChanged;

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.Caption := 'Email Server Name:';
  L.Top := ProviderBox.Top + ProviderBox.Height + ScaleY(12);
  HostEdit := TNewEdit.Create(MailSrvPage);
  HostEdit.Parent := MailSrvPage.Surface;
  HostEdit.Top := L.Top + L.Height + ScaleY(4);
  HostEdit.Width := MailSrvPage.SurfaceWidth;

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.Caption := 'Email Port (587 uses STARTTLS, 465 uses TLS):';
  L.Top := HostEdit.Top + HostEdit.Height + ScaleY(12);
  PortBox := TNewComboBox.Create(MailSrvPage);
  PortBox.Parent := MailSrvPage.Surface;
  PortBox.Style := csDropDown;
  PortBox.Top := L.Top + L.Height + ScaleY(4);
  PortBox.Width := ScaleX(120);
  PortBox.Items.Add('587');
  PortBox.Items.Add('465');

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.AutoSize := False;
  L.WordWrap := True;
  L.Width := MailSrvPage.SurfaceWidth;
  L.Height := ScaleY(48);
  L.Top := PortBox.Top + PortBox.Height + ScaleY(16);
  L.Caption := 'For Gmail and Microsoft 365, setup sets the name and the port. For all other email servers (SMTP), choose "Other email server". ' +
    'Type the server name. Then choose port 587 or 465, or type a different port.';

  ProviderBox.ItemIndex := 0;
  ProviderChanged(nil);
end;

// ---------------------------------------------------------------- Z2: check page and test buttons
// Everything here runs `aam.exe check` (2.1 plan 4.1) from {tmp}, before anything is installed. The answers the
// wizard has collected so far go to the same ACL-protected folder as the install's answers file and are deleted
// right after the call. Their content is never logged.

const
  SlotCloud = 0;
  SlotMail = 1;
  SlotNas = 2;
  SlotWake = 3;
  SlotShut = 4;
  GrpPreinstall = 'preinstall';
  GrpMail = 'mail';
  GrpNas = 'nas';
  GrpWolSend = 'wol-send';
  GrpNasReach = 'nas-reach';
  GrpNasShutdown = 'nas-shutdown';
  GrpGcs = 'gcs';
  WaitLimitMs = 180000;
  WaitStepMs = 5000;

// Defined further down (the checks on Next and the answers file); the button handlers below need them.
function CheckRecipPage(): String; forward;
function CheckNasPage(): String; forward;
function CheckWakePage(): String; forward;
function WriteAnswersFile(var FileName: String; var Err: String): Boolean; forward;
procedure DeleteAnswersDir(); forward;

function IsFirstInstallWizard(): Boolean;
begin
  Result := (not UpgradeMode) and (not KeptMode) and (AnswersParam = '');
end;

function PadRight(const S: String; N: Integer): String;
begin
  Result := S;
  while Length(Result) < N do Result := Result + ' ';
end;

// Sentence makes sure a message ends with a full stop.
function Sentence(const S: String): String;
var
  L: String;
begin
  Result := Trim(S);
  if Result = '' then Exit;
  L := Copy(Result, Length(Result), 1);
  if (L <> '.') and (L <> '!') and (L <> '?') then Result := Result + '.';
end;

function JoinText(const A, B: String): String;
begin
  if A = '' then Result := B
  else if B = '' then Result := A
  else Result := A + ' ' + B;
end;

function NasServer(): String;
var
  R: String;
  P: Integer;
begin
  R := Copy(NasPath(), 3, Length(NasPath()));
  P := Pos('\', R);
  if P > 0 then R := Copy(R, 1, P - 1);
  Result := R;
end;

// CheckLabel names a preinstall row in plain words (the ids are those of v2/internal/setup/check.go).
function CheckLabel(const Id: String): String;
begin
  Result := Id;
  if Id = 'admin' then Result := 'Administrator Rights'
  else if Id = 'windows' then Result := 'Windows Version'
  else if Id = 'disk' then Result := 'Free Disk Space'
  else if Id = 'port' then Result := 'Dashboard Port'
  else if Id = 'source' then Result := 'Source Folder'
  else if Id = 'clock' then Result := 'Clock'
  else if Id = 'longpaths' then Result := 'Long Paths'
  else if Id = 'vss' then Result := 'Volume Shadow Copy';
end;

function StateWord(const State: String): String;
begin
  Result := State;
  if State = 'NOT_TESTED' then Result := 'Not Tested'
  else if State = 'PASS' then Result := 'Passed'
  else if State = 'WARN' then Result := 'Warning'
  else if State = 'FAIL' then Result := 'Failed';
end;

// TakeLine cuts the first line off S (without its line break).
function TakeLine(var S: String; var Line: String): Boolean;
var
  P: Integer;
begin
  Result := S <> '';
  if not Result then Exit;
  P := Pos(#10, S);
  if P = 0 then
  begin
    Line := S;
    S := '';
  end else
  begin
    Line := Copy(S, 1, P - 1);
    S := Copy(S, P + 1, Length(S));
  end;
  if (Line <> '') and (Copy(Line, Length(Line), 1) = #13) then Line := Copy(Line, 1, Length(Line) - 1);
end;

// ParseCheckLine splits "id<TAB>STATE<TAB>message<TAB>fix" (always three tabs).
function ParseCheckLine(const Line: String; var Id, State, Msg, Fix: String): Boolean;
var
  R: String;
  P: Integer;
begin
  Result := False;
  R := Line;
  P := Pos(#9, R);
  if P = 0 then Exit;
  Id := Copy(R, 1, P - 1);
  R := Copy(R, P + 1, Length(R));
  P := Pos(#9, R);
  if P = 0 then Exit;
  State := Copy(R, 1, P - 1);
  R := Copy(R, P + 1, Length(R));
  P := Pos(#9, R);
  if P = 0 then Exit;
  Msg := Trim(Copy(R, 1, P - 1));
  Fix := Trim(Copy(R, P + 1, Length(R)));
  Result := True;
end;

function ParseFirstLine(const Lines: String; var Id, State, Msg, Fix: String): Boolean;
var
  S, L: String;
begin
  Result := False;
  S := Lines;
  while TakeLine(S, L) do
    if ParseCheckLine(L, Id, State, Msg, Fix) then
    begin
      Result := True;
      Exit;
    end;
end;

function EnsureCheckTools(var Err: String): Boolean;
begin
  Result := True;
  if ToolsReady then Exit;
  try
    ExtractTemporaryFile('aam.exe');
    ExtractTemporaryFile('rclone.exe');
    ToolsReady := FileExists(ExpandConstant('{tmp}\aam.exe')) and FileExists(ExpandConstant('{tmp}\rclone.exe'));
    if not ToolsReady then Err := 'setup could not unpack the check program';
  except
    Err := GetExceptionMessage;
  end;
  Result := ToolsReady;
end;

// RunAam runs `aam check --only <Group> <Extra>` (with --answers when AnsFile is not empty). It returns True when
// the checks ran (exit 0), with their output in Lines; otherwise Reason says why they could not run.
function RunAam(const AnsFile, Group, Extra: String; var Lines, Reason: String): Boolean;
var
  Args, OutF, ErrF, ErrText: String;
  Data: AnsiString;
  RC: Integer;
begin
  Result := False;
  Lines := '';
  Reason := '';
  if not EnsureCheckTools(Reason) then
  begin
    Reason := 'setup could not unpack the check program (' + Reason + ')';
    Exit;
  end;
  OutF := ExpandConstant('{tmp}\aam-check-out.txt');
  ErrF := ExpandConstant('{tmp}\aam-check-err.txt');
  DeleteFile(OutF);
  DeleteFile(ErrF);
  Args := 'check';
  if AnsFile <> '' then Args := Args + ' --answers "' + AnsFile + '"';
  Args := Args + ' --only ' + Group;
  if Extra <> '' then Args := Args + ' ' + Extra;
  if not Exec(ExpandConstant('{cmd}'),
      '/C ""' + ExpandConstant('{tmp}\aam.exe') + '" ' + Args + ' > "' + OutF + '" 2> "' + ErrF + '""',
      '', SW_HIDE, ewWaitUntilTerminated, RC) then
  begin
    Reason := 'setup could not start the check program (' + SysErrorMessage(RC) + ')';
    Exit;
  end;
  if RC = 0 then
  begin
    if LoadStringFromFile(OutF, Data) then Lines := String(Data);
    Result := True;
  end else
  begin
    ErrText := '';
    if LoadStringFromFile(ErrF, Data) then ErrText := String(Data);
    if TakeLine(ErrText, Reason) then Reason := Trim(Reason) else Reason := '';
    if Reason = '' then Reason := 'the check program stopped with exit code ' + IntToStr(RC);
    if Length(Reason) > 300 then Reason := Copy(Reason, 1, 300);
  end;
  DeleteFile(OutF);
  DeleteFile(ErrF);
end;

// ---- the check page (preinstall group)

function CheckRowText(const Id, State, Msg: String): String;
begin
  Result := PadRight(CheckLabel(Id), 24) + PadRight(StateWord(State), 12);
  if Msg <> '' then Result := Result + Msg;
end;

procedure RunCheckPage();
var
  AnsFile, Err, Lines, Reason, S, L, Id, State, Msg, Fix, Extra, MemoText: String;
  Ran: Boolean;
  Warns: Integer;
begin
  CheckFailCount := 0;
  Warns := 0;
  PreText := '';
  PreWarnFixes := '';
  PreReason := '';
  PreRan := False;
  CheckMemo.Text := '';
  CheckSummary.Font.Color := clWindowText;
  CheckSummary.Caption := 'Setup checks the main server. Please wait a few seconds.';
  CheckAgainBtn.Enabled := False;
  WizardForm.NextButton.Enabled := False;
  CheckSummary.Repaint;
  try
    Extra := '';
    if UpgradeMode then Extra := '--upgrade';
    if IsFirstInstallWizard() then
    begin
      // The answers file carries the source folder and the dashboard port to the checks.
      if WriteAnswersFile(AnsFile, Err) then
      begin
        try
          Ran := RunAam(AnsFile, GrpPreinstall, Extra, Lines, Reason);
        finally
          DeleteAnswersDir();
        end;
      end else
      begin
        Ran := False;
        Reason := Err;
      end;
    end else
      Ran := RunAam('', GrpPreinstall, Extra, Lines, Reason);

    if not Ran then
    begin
      PreReason := Reason;
      CheckSummary.Font.Color := clMaroon;
      CheckSummary.Caption := 'The checks did not run (' + Reason + '). To try again, press Check Again. To continue, press Next. ' +
        'Setup checks again during the install.';
      Exit;
    end;
    PreRan := True;
    MemoText := '';
    S := Lines;
    while TakeLine(S, L) do
      if ParseCheckLine(L, Id, State, Msg, Fix) then
      begin
        MemoText := MemoText + CheckRowText(Id, State, Msg) + #13#10;
        PreText := PreText + '  ' + CheckRowText(Id, State, Msg) + #13#10;
        if State = 'FAIL' then CheckFailCount := CheckFailCount + 1;
        if State = 'WARN' then
        begin
          Warns := Warns + 1;
          if Fix <> '' then PreWarnFixes := PreWarnFixes + CheckLabel(Id) + ': ' + Fix + #13#10;
        end;
        if (Fix <> '') and (State <> 'PASS') then MemoText := MemoText + '    What To Do: ' + Fix + #13#10;
      end;
    CheckMemo.Text := MemoText;
    if CheckFailCount > 0 then
    begin
      CheckSummary.Font.Color := clMaroon;
      CheckSummary.Caption := 'Setup cannot continue. Number of problems to fix first: ' + IntToStr(CheckFailCount) + '. Read ' +
        '"What To Do" under each Failed row. Fix the problem. Then press Check Again.';
    end
    else if Warns > 0 then
      CheckSummary.Caption := 'Nothing stops the install. Number of warnings: ' + IntToStr(Warns) + '. ' +
        'Each warning says what to do. To continue, press Next.'
    else
      CheckSummary.Caption := 'All checks passed. Press Next to continue.';
  finally
    CheckAgainBtn.Enabled := True;
    WizardForm.NextButton.Enabled := True;
  end;
end;

procedure CheckAgainClick(Sender: TObject);
begin
  RunCheckPage();
end;

// ---- the test buttons

function PrintOf(Slot: Integer): String;
begin
  Result := '';
  if Slot = SlotCloud then
    Result := CloudBucket() + '|' + CloudPrefix() + '|' + KeyFile() + '|' + ProxyText()
  else if Slot = SlotMail then
    Result := SmtpHost() + '|' + SmtpPortText() + '|' + SmtpUser() + '|' + SmtpPassword() + '|' + Sender() + '|' +
      Alerts() + '|' + ProxyText()
  else if Slot = SlotNas then
    Result := NasPath() + '|' + NasUser() + '|' + NasPassword()
  else if Slot = SlotWake then
    Result := NasPath() + '|' + WakeMAC() + '|' + WakeBroadcast()
  else if Slot = SlotShut then
    Result := NasPath() + '|' + NasUser() + '|' + NasPassword();
end;

function ResultText(Slot: Integer): String;
var
  St: String;
begin
  St := RState[Slot];
  Result := '';
  if St = 'PASS' then Result := 'Passed. ' + Sentence(RMsg[Slot])
  else if St = 'WARN' then Result := 'Warning. ' + JoinText(Sentence(RMsg[Slot]), RFix[Slot])
  else if St = 'FAIL' then Result := 'Failed. ' + JoinText(Sentence(RMsg[Slot]), RFix[Slot])
  else if St = 'NOTT' then Result := 'Not tested. ' + JoinText(Sentence(RMsg[Slot]), RFix[Slot])
  else if St = 'SKIP' then Result := 'Skipped. The install report says "Not Tested".'
  else if St = 'CANCEL' then Result := 'Stopped. The install report says "Not Tested".'
  else if St = 'STALE' then Result := 'The values changed after the last test. Do the test again, or skip it.';
end;

procedure SetResult(Slot: Integer; const State, Msg, Fix: String);
begin
  RState[Slot] := State;
  RMsg[Slot] := Msg;
  RFix[Slot] := Fix;
  RPrint[Slot] := PrintOf(Slot);
  ResLabel[Slot].Caption := ResultText(Slot);
  if State = 'PASS' then ResLabel[Slot].Font.Color := clGreen
  else if (State = 'FAIL') or (State = 'WARN') then ResLabel[Slot].Font.Color := clMaroon
  else ResLabel[Slot].Font.Color := clWindowText;
  ResLabel[Slot].Repaint;
end;

// RefreshSlots turns a result into STALE when the values it tested were edited afterwards, so the report never
// shows a PASS for values that were not tested.
procedure RefreshSlots();
var
  I: Integer;
begin
  for I := 0 to 4 do
    if (RState[I] <> 'NONE') and (RState[I] <> 'STALE') and (RPrint[I] <> PrintOf(I)) then
    begin
      RState[I] := 'STALE';
      ResLabel[I].Caption := ResultText(I);
      ResLabel[I].Font.Color := clWindowText;
    end;
end;

procedure SetSlotBusy(Slot: Integer; Busy: Boolean);
begin
  TestBtn[Slot].Enabled := not Busy;
  SkipBtn[Slot].Enabled := not Busy;
  WizardForm.NextButton.Enabled := not Busy;
  WizardForm.BackButton.Enabled := not Busy;
end;

procedure UpdateShutButtons();
begin
  if WakeShutTick = nil then Exit;
  WakeShutTick.Enabled := NasShutdownBox.Checked;
  if not NasShutdownBox.Checked then WakeShutTick.Checked := False;
  TestBtn[SlotShut].Enabled := NasShutdownBox.Checked and WakeShutTick.Checked;
end;

procedure WakeShutTickClick(Sender: TObject);
begin
  UpdateShutButtons();
end;

// WaitForNas asks `nas-reach` every 5 seconds for up to 3 minutes on a progress page with a Cancel button.
// WantUp: wait until the NAS answers; otherwise until it stops answering. Returns 1 reached, 0 time ran out,
// -1 cancelled, -2 the check could not run (Reason says why). Secs is the time taken.
function WaitForNas(const AnsFile, Title: String; WantUp: Boolean; var Secs: Integer; var Reason: String): Integer;
var
  Start, T: Cardinal;
  Lines, Id, State, Msg, Fix: String;
  Answers: Boolean;
begin
  Result := 0;
  Secs := 0;
  WaitActive := True;
  WaitCancelled := False;
  WaitPage.SetText(Title, 'Setup asks the NAS every 5 seconds for 3 minutes at most. To stop, press Cancel.');
  WaitPage.SetProgress(0, WaitLimitMs div 1000);
  WaitPage.Show;
  try
    Start := GetTickCount;
    while True do
    begin
      T := GetTickCount;
      while ((GetTickCount - T) < WaitStepMs) and (not WaitCancelled) do
      begin
        Sleep(100);
        // SetProgress also lets the wizard handle its messages, so the Cancel button works during the wait.
        WaitPage.SetProgress(Integer((GetTickCount - Start) div 1000), WaitLimitMs div 1000);
      end;
      if WaitCancelled then
      begin
        Result := -1;
        Break;
      end;
      if not RunAam(AnsFile, GrpNasReach, '', Lines, Reason) then
      begin
        Result := -2;
        Break;
      end;
      Secs := (GetTickCount - Start) div 1000;
      if not ParseFirstLine(Lines, Id, State, Msg, Fix) then
      begin
        Reason := 'the check did not answer';
        Result := -2;
        Break;
      end;
      Answers := State = 'PASS';
      if Answers = WantUp then
      begin
        Result := 1;
        Break;
      end;
      if (GetTickCount - Start) >= WaitLimitMs then
      begin
        Result := 0;
        Break;
      end;
      WaitPage.SetProgress(Secs, WaitLimitMs div 1000);
    end;
  finally
    WaitPage.Hide;
    WaitActive := False;
  end;
end;

// RunOneTest runs one group with the answers so far and records its first line in the slot.
procedure RunOneTest(Slot: Integer; const Group, Extra: String);
var
  AnsFile, Err, Lines, Reason, Id, State, Msg, Fix: String;
  Ran: Boolean;
begin
  ResLabel[Slot].Font.Color := clWindowText;
  ResLabel[Slot].Caption := 'The test is in progress. Please wait.';
  ResLabel[Slot].Repaint;
  SetSlotBusy(Slot, True);
  try
    if not WriteAnswersFile(AnsFile, Err) then
    begin
      SetResult(Slot, 'NOTT', 'The test did not start: ' + Err + '.', 'You can skip it. No data is lost.');
      Exit;
    end;
    try
      Ran := RunAam(AnsFile, Group, Extra, Lines, Reason);
    finally
      DeleteAnswersDir();
    end;
    if not Ran then
      SetResult(Slot, 'NOTT', 'The test did not run: ' + Reason + '.', 'You can skip it. Setup checks again during the install.')
    else if not ParseFirstLine(Lines, Id, State, Msg, Fix) then
      SetResult(Slot, 'NOTT', 'The test did not answer.', 'You can skip it.')
    else if State = 'PASS' then SetResult(Slot, 'PASS', Msg, Fix)
    else if State = 'WARN' then SetResult(Slot, 'WARN', Msg, Fix)
    else if State = 'FAIL' then SetResult(Slot, 'FAIL', Msg, Fix)
    else SetResult(Slot, 'NOTT', Msg, Fix);
  finally
    SetSlotBusy(Slot, False);
    UpdateShutButtons();
  end;
end;

procedure SkipTest(Slot: Integer);
begin
  SetResult(Slot, 'SKIP', '', '');
end;

procedure TestCloudClick(Sender: TObject);
var
  Msg: String;
begin
  Msg := KeyProblem(KeyFile());
  if Msg <> '' then
  begin
    MsgBox(Msg, mbError, MB_OK);
    Exit;
  end;
  RunOneTest(SlotCloud, GrpGcs, '');
end;

procedure SkipCloudClick(Sender: TObject);
begin
  SkipTest(SlotCloud);
end;

procedure TestMailClick(Sender: TObject);
var
  Msg: String;
begin
  Msg := CheckRecipPage();
  if Msg <> '' then
  begin
    MsgBox(Msg, mbError, MB_OK);
    Exit;
  end;
  RunOneTest(SlotMail, GrpMail, '');
end;

procedure SkipMailClick(Sender: TObject);
begin
  SkipTest(SlotMail);
end;

procedure TestNasClick(Sender: TObject);
var
  Msg: String;
begin
  if NasPath() = '' then
    Msg := 'Type the NAS path first, or press Skip.'
  else
    Msg := CheckNasPage();
  if Msg <> '' then
  begin
    MsgBox(Msg, mbError, MB_OK);
    Exit;
  end;
  RunOneTest(SlotNas, GrpNas, '');
end;

procedure SkipNasClick(Sender: TObject);
begin
  SkipTest(SlotNas);
end;

procedure TestWakeClick(Sender: TObject);
var
  AnsFile, Err, Lines, Reason, Id, State, Msg, Fix: String;
  Ran: Boolean;
  Secs, W: Integer;
begin
  Msg := CheckWakePage();
  if (Msg = '') and ((WakeMAC() = '') or (WakeBroadcast() = '')) then
    Msg := 'Type the MAC address and the broadcast address first, or press Skip.';
  if Msg <> '' then
  begin
    MsgBox(Msg, mbError, MB_OK);
    Exit;
  end;
  ResLabel[SlotWake].Font.Color := clWindowText;
  ResLabel[SlotWake].Caption := 'Setup sends the wake-up packet. Please wait.';
  ResLabel[SlotWake].Repaint;
  SetSlotBusy(SlotWake, True);
  try
    if not WriteAnswersFile(AnsFile, Err) then
    begin
      SetResult(SlotWake, 'NOTT', 'The test did not start: ' + Err + '.', 'You can skip it.');
      Exit;
    end;
    try
      Ran := RunAam(AnsFile, GrpWolSend, '', Lines, Reason);
      if not Ran then
        SetResult(SlotWake, 'NOTT', 'The test did not run: ' + Reason + '.', 'You can skip it.')
      else if not ParseFirstLine(Lines, Id, State, Msg, Fix) then
        SetResult(SlotWake, 'NOTT', 'The test did not answer.', 'You can skip it.')
      else if State = 'WARN' then SetResult(SlotWake, 'WARN', Msg, Fix)
      else if State = 'FAIL' then SetResult(SlotWake, 'FAIL', Msg, Fix)
      else if State <> 'PASS' then SetResult(SlotWake, 'NOTT', Msg, Fix)
      else
      begin
        // Packet sent: wait for the NAS to answer on port 445.
        W := WaitForNas(AnsFile, 'Wait For The NAS To Wake Up', True, Secs, Reason);
        if W = 1 then
          SetResult(SlotWake, 'PASS', 'The NAS woke up after ' + IntToStr(Secs) + ' seconds.', '')
        else if W = 0 then
          SetResult(SlotWake, 'FAIL', 'The NAS did not answer in 3 minutes.',
            'The NAS did not wake. Make sure that Wake-on-LAN is on in the BIOS and in the network card of the NAS. Make sure that the MAC address ' +
            'is correct and that the NAS is in the same network.')
        else if W = -1 then
          SetResult(SlotWake, 'CANCEL', '', '')
        else
          SetResult(SlotWake, 'NOTT', 'The wait did not run: ' + Reason + '.', 'You can skip it.');
      end;
    finally
      DeleteAnswersDir();
    end;
  finally
    SetSlotBusy(SlotWake, False);
    UpdateShutButtons();
  end;
end;

procedure SkipWakeClick(Sender: TObject);
begin
  SkipTest(SlotWake);
end;

procedure TestShutClick(Sender: TObject);
var
  AnsFile, Err, Lines, Reason, Id, State, Msg, Fix: String;
  Ran: Boolean;
  Secs, W: Integer;
begin
  if (not NasShutdownBox.Checked) or (not WakeShutTick.Checked) then
  begin
    MsgBox('Tick "Shut The NAS Down After Its Backup" on the NAS page. Tick "Shut Down The NAS Now To Do This Test" ' +
      'below. Without both ticks, setup does not shut down the NAS.', mbError, MB_OK);
    Exit;
  end;
  Msg := CheckNasPage();
  if Msg <> '' then
  begin
    MsgBox(Msg, mbError, MB_OK);
    Exit;
  end;
  if MsgBox('WARNING: This test SHUTS DOWN the NAS "' + NasServer() + '" now.' + #13#10 + #13#10 +
      'All NAS services stop until a person turns on the NAS again. Make sure that no one uses the NAS.' + #13#10 + #13#10 +
      'Do you want to shut down the NAS now?', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) <> IDYES then Exit;
  ResLabel[SlotShut].Font.Color := clWindowText;
  ResLabel[SlotShut].Caption := 'Setup sends the shutdown command. Please wait.';
  ResLabel[SlotShut].Repaint;
  SetSlotBusy(SlotShut, True);
  try
    if not WriteAnswersFile(AnsFile, Err) then
    begin
      SetResult(SlotShut, 'NOTT', 'The test did not start: ' + Err + '. Setup did not send a shutdown command.', 'You can skip it.');
      Exit;
    end;
    try
      Ran := RunAam(AnsFile, GrpNasShutdown, '--i-know-it-shuts-down', Lines, Reason);
      if not Ran then
        SetResult(SlotShut, 'NOTT', 'The test did not run: ' + Reason + '.', 'You can skip it.')
      else if not ParseFirstLine(Lines, Id, State, Msg, Fix) then
        SetResult(SlotShut, 'NOTT', 'The test did not answer.', 'You can skip it.')
      else if State = 'FAIL' then SetResult(SlotShut, 'FAIL', Msg, Fix)
      else if State <> 'PASS' then SetResult(SlotShut, 'NOTT', Msg, Fix)
      else
      begin
        // The NAS took the command: wait for port 445 to stop answering.
        W := WaitForNas(AnsFile, 'Wait For The NAS To Turn Off', False, Secs, Reason);
        if W = 1 then
          SetResult(SlotShut, 'PASS', 'The NAS turned off after ' + IntToStr(Secs) + ' seconds. The NAS is off after the ' +
            'shutdown test, so setup does not check it again.', '')
        else if W = 0 then
          SetResult(SlotShut, 'FAIL', 'The NAS accepted the shutdown command but still answered after 3 minutes.',
            'Shutdown after backup can fail here. Clear the tick on the NAS page. Or ask the NAS maker how to shut down the NAS from another computer.')
        else if W = -1 then
          SetResult(SlotShut, 'CANCEL', '', '')
        else
          SetResult(SlotShut, 'NOTT', 'The wait did not run: ' + Reason + '.', 'Check manually if the NAS is off.');
      end;
    finally
      DeleteAnswersDir();
    end;
  finally
    SetSlotBusy(SlotShut, False);
    UpdateShutButtons();
  end;
end;

procedure SkipShutClick(Sender: TObject);
begin
  WakeShutTick.Checked := False;
  SkipTest(SlotShut);
end;

// ---- building the controls

procedure NoteBottom(Page: TWizardPage; Bottom: Integer);
var
  D: Integer;
begin
  D := Bottom + ScaleY(6) - Page.SurfaceHeight;
  if D > GrowBy then GrowBy := D;
end;

// AddTestRow puts "Test" and "Skip" buttons and a result line on a page, starting at Top. It returns the bottom.
function AddTestRow(Page: TWizardPage; Slot, Top: Integer; const TestCaption: String): Integer;
begin
  TestBtn[Slot] := TNewButton.Create(Page);
  TestBtn[Slot].Parent := Page.Surface;
  TestBtn[Slot].Caption := TestCaption;
  TestBtn[Slot].Left := 0;
  TestBtn[Slot].Top := Top;
  TestBtn[Slot].Width := ScaleX(130);
  TestBtn[Slot].Height := ScaleY(25);
  SkipBtn[Slot] := TNewButton.Create(Page);
  SkipBtn[Slot].Parent := Page.Surface;
  SkipBtn[Slot].Caption := 'Skip This Test';
  SkipBtn[Slot].Left := TestBtn[Slot].Width + ScaleX(8);
  SkipBtn[Slot].Top := Top;
  SkipBtn[Slot].Width := ScaleX(110);
  SkipBtn[Slot].Height := ScaleY(25);
  ResLabel[Slot] := TNewStaticText.Create(Page);
  ResLabel[Slot].Parent := Page.Surface;
  ResLabel[Slot].AutoSize := False;
  ResLabel[Slot].WordWrap := True;
  ResLabel[Slot].Left := 0;
  ResLabel[Slot].Top := Top + ScaleY(25) + ScaleY(4);
  ResLabel[Slot].Width := Page.SurfaceWidth;
  ResLabel[Slot].Height := ScaleY(48);
  ResLabel[Slot].Caption := 'Not tested yet. You can do the test now, or skip it. The report shows which.';
  RState[Slot] := 'NONE';
  Result := ResLabel[Slot].Top + ResLabel[Slot].Height;
  NoteBottom(Page, Result);
end;

procedure CreateCheckPage(AfterID: Integer);
begin
  CheckPage := CreateCustomPage(AfterID, 'Checks Before Install',
    'Setup checks the main server before it copies files.');
  CheckSummary := TNewStaticText.Create(CheckPage);
  CheckSummary.Parent := CheckPage.Surface;
  CheckSummary.AutoSize := False;
  CheckSummary.WordWrap := True;
  CheckSummary.Left := 0;
  CheckSummary.Top := 0;
  CheckSummary.Width := CheckPage.SurfaceWidth;
  CheckSummary.Height := ScaleY(34);
  CheckSummary.Caption := '';
  CheckMemo := TNewMemo.Create(CheckPage);
  CheckMemo.Parent := CheckPage.Surface;
  CheckMemo.Left := 0;
  CheckMemo.Top := ScaleY(38);
  CheckMemo.Width := CheckPage.SurfaceWidth;
  CheckMemo.Height := CheckPage.SurfaceHeight - ScaleY(38) - ScaleY(34);
  CheckMemo.Anchors := [akLeft, akTop, akRight, akBottom];
  CheckMemo.ReadOnly := True;
  CheckMemo.ScrollBars := ssVertical;
  CheckMemo.WordWrap := True;
  CheckMemo.Font.Name := 'Consolas';
  CheckAgainBtn := TNewButton.Create(CheckPage);
  CheckAgainBtn.Parent := CheckPage.Surface;
  CheckAgainBtn.Caption := 'Check Again';
  CheckAgainBtn.Width := ScaleX(110);
  CheckAgainBtn.Height := ScaleY(25);
  CheckAgainBtn.Left := 0;
  CheckAgainBtn.Top := CheckPage.SurfaceHeight - ScaleY(28);
  CheckAgainBtn.Anchors := [akLeft, akBottom];
  CheckAgainBtn.OnClick := @CheckAgainClick;
end;

procedure NasHelpClick(Sender: TObject);
begin
  MsgBox('How To Prepare The NAS' + #13#10 + #13#10 +
    '1. On the NAS, make one user for the backup, for example aambackup. Use a strong password.' + #13#10 +
    '2. Make a shared folder for the backup, for example aam_backup. Give only this user Read, Write and Delete (Modify) on it.' + #13#10 +
    '3. Make sure that this main server can reach the NAS. Both must be in the same network. If the NAS is a Windows PC, ' +
    'set its network to Private and turn on "File and Printer Sharing".' + #13#10 +
    '4. Type the path (\\NAS-name\aam_backup), the user (NAS-name\aambackup) and the password on this page. Then press Test NAS.' + #13#10 + #13#10 +
    'If the NAS is a Windows PC, copy the folder ' + ExpandConstant('{app}') + '\tools\nas (after the install) to it. Read the file "README - Which file do I run.txt", ' +
    'then right-click the file for the Windows of that PC and choose Run as administrator. ' +
    'The file makes the user, the folder rights, the share and one firewall rule on that PC. Windows asks you for the password.' + #13#10 +
    'Setup does not make accounts on the NAS.', mbInformation, MB_OK);
end;

procedure CreateTestControls();
var
  B: Integer;
  W: TNewStaticText;
begin
  // Cloud: below the key file edit.
  B := AddTestRow(KeyPage, SlotCloud, KeyPage.Edits[0].Top + KeyPage.Edits[0].Height + ScaleY(20), 'Test Cloud');
  TestBtn[SlotCloud].OnClick := @TestCloudClick;
  SkipBtn[SlotCloud].OnClick := @SkipCloudClick;

  // Mail: below the two address edits.
  B := AddTestRow(RecipPage, SlotMail, RecipPage.Edits[1].Top + RecipPage.Edits[1].Height + ScaleY(20), 'Send Test Email');
  TestBtn[SlotMail].OnClick := @TestMailClick;
  SkipBtn[SlotMail].OnClick := @SkipMailClick;

  // NAS: below the shutdown box.
  B := AddTestRow(NasPage, SlotNas, NasShutdownBox.Top + NasShutdownBox.Height + ScaleY(14), 'Test NAS');
  TestBtn[SlotNas].OnClick := @TestNasClick;
  NasHelpBtn := TNewButton.Create(NasPage);
  NasHelpBtn.Parent := NasPage.Surface;
  NasHelpBtn.Caption := 'How To Prepare The NAS';
  NasHelpBtn.Left := TestBtn[SlotNas].Width + SkipBtn[SlotNas].Width + ScaleX(24);
  NasHelpBtn.Top := TestBtn[SlotNas].Top;
  NasHelpBtn.Width := ScaleX(170);
  NasHelpBtn.Height := ScaleY(25);
  NasHelpBtn.OnClick := @NasHelpClick;
  SkipBtn[SlotNas].OnClick := @SkipNasClick;

  // Wake-up and shutdown: below the two edits.
  B := AddTestRow(WakePage, SlotWake, WakePage.Edits[1].Top + WakePage.Edits[1].Height + ScaleY(14), 'Test Wake-Up');
  TestBtn[SlotWake].OnClick := @TestWakeClick;
  SkipBtn[SlotWake].OnClick := @SkipWakeClick;
  W := TNewStaticText.Create(WakePage);
  W.Parent := WakePage.Surface;
  W.AutoSize := False;
  W.WordWrap := True;
  W.Left := 0;
  W.Top := B + ScaleY(6);
  W.Width := WakePage.SurfaceWidth;
  W.Height := ScaleY(30);
  W.Font.Color := clMaroon;
  W.Caption := 'WARNING: The shutdown test shuts down the NAS. Do this test only if you use "Shut The NAS Down After ' +
    'its backup". The test runs only if you tick the box.';
  WakeShutTick := TNewCheckBox.Create(WakePage);
  WakeShutTick.Parent := WakePage.Surface;
  WakeShutTick.Left := 0;
  WakeShutTick.Top := W.Top + W.Height + ScaleY(2);
  WakeShutTick.Width := WakePage.SurfaceWidth;
  WakeShutTick.Caption := 'Shut Down The NAS Now To Do This Test (make sure that no one uses it)';
  WakeShutTick.Checked := False;
  WakeShutTick.OnClick := @WakeShutTickClick;
  B := AddTestRow(WakePage, SlotShut, WakeShutTick.Top + WakeShutTick.Height + ScaleY(6), 'Test Shutdown');
  TestBtn[SlotShut].OnClick := @TestShutClick;
  SkipBtn[SlotShut].OnClick := @SkipShutClick;
  TestBtn[SlotShut].Enabled := False;
  ResLabel[SlotShut].Caption := 'Not tested. To do this test, tick "Shut The NAS Down After Its Backup" on the NAS page. Tick "Shut Down The NAS Now To Do This Test" above. ' +
    'Or skip the test.';
end;

// ---- the report parts

function SlotLabel(Slot: Integer): String;
begin
  Result := '';
  if Slot = SlotCloud then Result := 'Cloud Key, Storage, Write'
  else if Slot = SlotMail then Result := 'Test Email'
  else if Slot = SlotNas then Result := 'NAS Login And Write'
  else if Slot = SlotWake then Result := 'NAS Wake-Up'
  else if Slot = SlotShut then Result := 'NAS Shutdown';
end;

// SlotNotApplicable: the item was never asked for (no NAS, no wake-up address, shutdown not chosen), so it needs
// no line in "What to do next".
function SlotNotApplicable(Slot: Integer): Boolean;
begin
  Result := False;
  if RState[Slot] <> 'NONE' then Exit;
  if (Slot <> SlotCloud) and (Slot <> SlotMail) and (NasPath() = '') then Result := True
  else if (Slot = SlotWake) and (WakeMAC() = '') then Result := True
  else if (Slot = SlotShut) and (not NasShutdownBox.Checked) then Result := True;
end;

function SlotReportText(Slot: Integer): String;
var
  St: String;
begin
  St := RState[Slot];
  Result := 'Not Tested (not run)';
  if St = 'PASS' then Result := JoinText('Passed.', RMsg[Slot])
  else if St = 'WARN' then Result := JoinText('Warning.', RMsg[Slot])
  else if St = 'FAIL' then Result := 'Failed, continued. ' + RMsg[Slot]
  else if St = 'NOTT' then Result := 'Not Tested (' + RMsg[Slot] + ')'
  else if St = 'SKIP' then Result := 'Not Tested (skipped)'
  else if St = 'CANCEL' then Result := 'Not Tested (stopped while waiting)'
  else if St = 'STALE' then Result := 'Not Tested (the values changed after the test)'
  else if (Slot <> SlotCloud) and (Slot <> SlotMail) and (NasPath() = '') then Result := 'Not Tested (no NAS chosen)'
  else if (Slot = SlotWake) and (WakeMAC() = '') then Result := 'Not Tested (not set)'
  else if (Slot = SlotShut) and (not NasShutdownBox.Checked) then Result := 'Not Tested (not chosen)';
end;

// ChecksReportBlock is "Checks before install": the preinstall rows and, after a first wizard install, one line
// for each test button. Empty when no checks were offered (an answers file was given).
function ChecksReportBlock(): String;
var
  Order: array[0..4] of Integer;
  I: Integer;
begin
  Result := '';
  if AnswersParam <> '' then Exit;
  if PreRan then Result := PreText
  else if PreReason <> '' then Result := '  The checks could not run: ' + PreReason + #13#10
  else if WizardSilent() then Result := '  Not run (silent setup).' + #13#10
  else Result := '  Not run.' + #13#10;
  if not IsFirstInstallWizard() then Exit;
  RefreshSlots();
  Order[0] := SlotMail;
  Order[1] := SlotNas;
  Order[2] := SlotWake;
  Order[3] := SlotShut;
  Order[4] := SlotCloud;
  for I := 0 to 4 do
    Result := Result + '  ' + PadRight(SlotLabel(Order[I]), 28) + SlotReportText(Order[I]) + #13#10;
end;

function SlotNextStep(Slot: Integer): String;
begin
  Result := '';
  if Slot = SlotCloud then Result := 'On the Dashboard, open Settings. In the section "Check And Restart", press "Check Now".'
  else if Slot = SlotMail then Result := 'On the Dashboard, open Settings. In the section "Email", press "Send Test Email".'
  else if Slot = SlotNas then Result := 'On the Dashboard, open Settings. In the section "Check And Restart", press "Check Now".'
  else if Slot = SlotWake then Result := 'Look at Status the next morning. The first nightly backup shows if the wake-up works.'
  else if Slot = SlotShut then Result := 'Look at Status the next morning. The first nightly backup shows if the shutdown works.';
end;

procedure AddStep(var Text: String; var N: Integer; const Line: String);
begin
  N := N + 1;
  Text := Text + '  ' + IntToStr(N) + '. ' + Line + #13#10;
end;

// DnsHostName is the full DNS host name of this computer: GetComputerNameString is the NetBIOS name, which Windows
// cuts to 15 characters. The dashboard address must use the DNS name (the Tcpip Hostname plus the primary DNS suffix).
function DnsHostName(): String;
var
  H, D: String;
begin
  H := '';
  D := '';
  if (not RegQueryStringValue(HKLM, 'SYSTEM\CurrentControlSet\Services\Tcpip\Parameters', 'Hostname', H)) or (Trim(H) = '') then
    H := GetComputerNameString();
  H := Trim(H);
  if RegQueryStringValue(HKLM, 'SYSTEM\CurrentControlSet\Services\Tcpip\Parameters', 'Domain', D) and (Trim(D) <> '') then
    Result := H + '.' + Trim(D)
  else
    Result := H;
end;

// FailedStepFromReport returns the first line of the aam.exe report that says a step "failed" (trimmed), or ''.
function FailedStepFromReport(const Report: String): String;
var
  S, L: String;
begin
  Result := '';
  S := Report;
  while TakeLine(S, L) do
  begin
    L := Trim(L);
    if (Pos(': failed', L) > 0) or (Pos(': FAILED', L) > 0) then
    begin
      Result := L;
      Exit;
    end;
  end;
end;

// NextStepsBlock is "What to do next": the same text goes into the report page and the saved file. One numbered
// line for each item that is not PASS, between opening the dashboard and the first run.
function NextStepsBlock(Good: Boolean): String;
var
  N, Slot: Integer;
  S, L, Port, Line: String;
begin
  Result := '';
  N := 0;
  Port := '8443';
  if IsFirstInstallWizard() and (ParsePortText(DashPortText()) > 0) then Port := DashPortText();
  if InstallNoService then
  begin
    // The install did not finish: there is no service and no dashboard. Do not point to either.
    if FailedStepName <> '' then
      AddStep(Result, N, 'Fix the step that failed: ' + FailedStepName)
    else
      AddStep(Result, N, 'Read the install report above. Fix the problem that it names.');
    AddStep(Result, N, 'Run this setup again. It can install over the program files that are now in the install folder.');
    AddStep(Result, N, 'If it fails again, send the saved install report to your AAM Backup support contact.');
    Exit;
  end;
  if not Good then
    AddStep(Result, N, 'Read the install report above. Fix the problem that it names. Then run this setup again.');
  Line := 'Open https://' + DnsHostName() + ':' + Port + '/ and log in as admin.';
  if not IsFirstInstallWizard() then Line := Line + ' (The port is the one set earlier.)';
  AddStep(Result, N, Line);
  S := PreWarnFixes;
  while TakeLine(S, L) do AddStep(Result, N, L);
  if (PreReason <> '') and (AnswersParam = '') then
    AddStep(Result, N, 'The checks before the install did not run (' + PreReason + '). On the Dashboard, open Settings and press "Check Now".');
  if IsFirstInstallWizard() then
  begin
    RefreshSlots();
    for Slot := 0 to 4 do
      if (RState[Slot] <> 'PASS') and (not SlotNotApplicable(Slot)) then
      begin
        L := SlotLabel(Slot) + ': ' + SlotReportText(Slot) + '.';
        if (RState[Slot] = 'FAIL') or (RState[Slot] = 'WARN') then L := L + ' ' + RFix[Slot];
        AddStep(Result, N, JoinText(L, SlotNextStep(Slot)));
      end;
  end;
  AddStep(Result, N, 'On the Dashboard, press "Run Backup Now" and watch the first backup.');
end;

// ---------------------------------------------------------------- values files (P304)
// AAM Cloud Setup writes "AAM Cloud values.txt" and the NAS file writes "AAM NAS values.txt". Both are lines of
// "Label: value" after a title line. The labels are the labels of the wizard boxes (FIELD_NAMES.md). The wizard reads
// the files from the folder of this setup (and its NAS folder) and fills the boxes. A value that fails the check of
// its own box is ignored, an unknown line is ignored, and a password is never read or written (App Password and
// NAS Password lines are comments). Every box stays editable.

var
  FillNote: TNewStaticText;
  LoadValuesBtn: TNewButton;
  FilledFrom: String;   // names of the values files that were read
  PendMac, PendBc, PendPort: String;
  WakeWanted: Integer;  // "NAS Turns On By Itself": 1 Yes, 0 No, -1 not in the file
  KeyNotFound: String;  // the file name of "Cloud Key File" when that file is not next to setup (P312)
  KeyFilesFound: Integer; // how many *-aam-key*.json PickKeyFile saw next to setup

function YesNoText(const V: String; var B: Boolean): Boolean;
begin
  Result := True;
  if (CompareText(V, 'Yes') = 0) or (CompareText(V, 'Y') = 0) or (CompareText(V, 'True') = 0) then B := True
  else if (CompareText(V, 'No') = 0) or (CompareText(V, 'N') = 0) or (CompareText(V, 'False') = 0) then B := False
  else Result := False;
end;

// True when the value was used (a box was filled). The note says when a file had nothing that could be used (P312).
function ApplyValue(const Lbl, V, BaseDir: String): Boolean;
var
  Key, F: String;
  B: Boolean;
begin
  Result := False;
  if (V = '') or (Copy(V, 1, 1) = '(') or (Length(V) > 300) or HasControlChar(V) then Exit;
  Key := Lowercase(Lbl);
  if Key = 'firm name' then
  begin
    if Length(V) <= 80 then begin FirmPage.Values[0] := V; Result := True; end;
  end
  else if Key = 'cloud storage name' then
  begin
    if BucketProblem(V) = '' then begin FirmPage.Values[1] := V; Result := True; end;
  end
  else if Key = 'folder in the cloud storage' then
  begin
    V := CleanPrefix(V);
    if PrefixProblem(V) = '' then begin FirmPage.Values[2] := V; Result := True; end;
  end
  else if Key = 'cloud key file' then
  begin
    // The key is looked for by its file name next to the values file first: Cloud Setup may have run on another
    // PC, and the key and the values file were copied into this kit folder (another path, another drive). Then next
    // to this setup. A full path is used only when no file of that name is in those folders. Not found: PickKeyFile looks for
    // one *-aam-key.json next to this setup.
    F := AddBackslash(BaseDir) + ExtractFileName(V);
    if KeyProblem(F) <> '' then F := AddBackslash(ExpandConstant('{src}')) + ExtractFileName(V);
    if KeyProblem(F) = '' then KeyPage.Values[0] := F
    else if ((Pos(':', V) > 0) or (Copy(V, 1, 2) = '\\')) and (KeyProblem(V) = '') then KeyPage.Values[0] := V
    else
    begin
      KeyNotFound := ExtractFileName(V);
      Exit;
    end;
    KeyNotFound := '';
    Result := True;
  end
  else if Key = 'email service' then
  begin
    if Copy(Lowercase(V), 1, 5) = 'gmail' then ProviderBox.ItemIndex := 0
    else if Copy(Lowercase(V), 1, 9) = 'microsoft' then ProviderBox.ItemIndex := 1
    else Exit;
    ProviderChanged(nil);
    Result := True;
  end
  else if Key = 'email server name' then
  begin
    if Lowercase(V) = 'smtp.gmail.com' then ProviderBox.ItemIndex := 0
    else if Lowercase(V) = 'smtp.office365.com' then ProviderBox.ItemIndex := 1
    else if ValidHostName(V) then
    begin
      ProviderBox.ItemIndex := 2;
      ProviderChanged(nil);
      HostEdit.Text := V;
      Result := True;
      Exit;
    end
    else Exit;
    ProviderChanged(nil);
    Result := True;
  end
  else if Key = 'email port' then
  begin
    if ParsePortText(V) > 0 then begin PendPort := V; Result := True; end;
  end
  else if Key = 'email account' then
  begin
    if ValidEmail(V) then begin MailPage.Values[0] := V; Result := True; end;
  end
  else if Key = 'sender address' then
  begin
    if ValidEmail(V) then begin MailPage.Values[2] := V; Result := True; end;
  end
  else if Key = 'alerts go to' then
  begin
    if FirstBadAddress(V) = '' then begin RecipPage.Values[0] := V; Result := True; end;
  end
  else if Key = 'reports go to' then
  begin
    if FirstBadAddress(V) = '' then begin RecipPage.Values[1] := V; Result := True; end;
  end
  else if Key = 'nas path' then
  begin
    V := CleanNasPath(V);
    if NasPathProblem(V) = '' then begin NasPage.Values[0] := V; Result := True; end;
  end
  else if Key = 'nas user' then
  begin
    if not NasUserProblem(V) then begin NasPage.Values[1] := V; Result := True; end;
  end
  else if Key = 'nas turns on by itself' then
  begin
    if YesNoText(V, B) then
    begin
      if B then WakeWanted := 1 else WakeWanted := 0;
      Result := True;
    end;
  end
  else if Key = 'nas mac address' then
  begin
    if MacProblem(V) = '' then begin PendMac := V; Result := True; end;
  end
  else if Key = 'nas broadcast address' then
  begin
    if BroadcastProblem(V) = '' then begin PendBc := V; Result := True; end;
  end
  else if Key = 'nas shuts down after backup' then
  begin
    if YesNoText(V, B) then begin NasShutdownBox.Checked := B; Result := True; end;
  end;
  // "NAS IP Address", "NAS Password", "App Password" and every unknown label: ignored.
end;

// Reads the lines of a values file. LoadStringsFromFile reads ANSI and UTF-8 (with or without BOM). A file saved as
// UTF-16 ("Unicode" in Notepad, or "> file" in Windows PowerShell 5) has a BOM FF FE or FE FF: it is decoded here, so
// that it is not read as empty lines (P312). A values file is small: more than 64 KB is not a values file.
function LoadValuesLines(const FileName: String; var Lines: TArrayOfString): Boolean;
var
  Raw: AnsiString;
  T, Cur: String;
  I, C, N: Integer;
  BE: Boolean;
begin
  Result := False;
  if not LoadStringFromFile(FileName, Raw) then Exit;
  if Length(Raw) > 65536 then Exit;
  if (Length(Raw) < 2) or not (((Ord(Raw[1]) = $FF) and (Ord(Raw[2]) = $FE)) or ((Ord(Raw[1]) = $FE) and (Ord(Raw[2]) = $FF))) then
  begin
    Result := LoadStringsFromFile(FileName, Lines);
    Exit;
  end;
  BE := Ord(Raw[1]) = $FE;
  T := '';
  I := 3;
  while I + 1 <= Length(Raw) do
  begin
    if BE then C := Ord(Raw[I]) * 256 + Ord(Raw[I + 1]) else C := Ord(Raw[I]) + Ord(Raw[I + 1]) * 256;
    T := T + Chr(C);
    I := I + 2;
  end;
  N := 0;
  Cur := '';
  SetArrayLength(Lines, 0);
  for I := 1 to Length(T) + 1 do
  begin
    if (I > Length(T)) or (T[I] = #10) or (T[I] = #13) then
    begin
      // #13#10 is one line end; the end of the text ends the last line only when it has text
      if (I <= Length(T)) and (T[I] = #10) and (I > 1) and (T[I - 1] = #13) then Continue;
      if (I > Length(T)) and (Cur = '') then Break;
      SetArrayLength(Lines, N + 1);
      Lines[N] := Cur;
      N := N + 1;
      Cur := '';
    end
    else
      Cur := Cur + T[I];
  end;
  Result := True;
end;

// Adds "name (title line of the file)" to FilledFrom, so the person sees which client the file was made for
// ("AAM NAS values (made <date> on <PC>)"). Note is an extra remark, or ''.
function ReadValuesFileNote(const FileName, Note: String): Boolean;
var
  Lines: TArrayOfString;
  I, Q, Used: Integer;
  Lbl, V, Title: String;
begin
  Result := False;
  if not FileExists(FileName) then Exit;
  if not LoadValuesLines(FileName, Lines) then Exit;
  Used := 0;
  PendMac := '';
  PendBc := '';
  PendPort := '';
  WakeWanted := -1;
  for I := 0 to GetArrayLength(Lines) - 1 do
  begin
    Q := Pos(':', Lines[I]);
    if Q > 1 then
    begin
      Lbl := Trim(Copy(Lines[I], 1, Q - 1));
      V := Trim(Copy(Lines[I], Q + 1, Length(Lines[I])));
      if ApplyValue(Lbl, V, ExtractFileDir(FileName)) then Used := Used + 1;
    end;
  end;
  if (PendPort <> '') and (ProviderBox.ItemIndex = 2) then PortBox.Text := PendPort;
  if WakeWanted <> 0 then
  begin
    if PendMac <> '' then WakePage.Values[0] := PendMac;
    if PendBc <> '' then WakePage.Values[1] := PendBc;
  end;
  Title := '';
  if GetArrayLength(Lines) > 0 then
  begin
    Title := Trim(Lines[0]);
    if (Length(Title) > 120) or HasControlChar(Title) then Title := '';
    // A first line that is a "Label: value" line is not a title.
    if (Pos(':', Title) > 1) and (Pos('(', Title) = 0) then Title := '';
  end;
  // One line for each file: the note on the first wizard page shows them under each other.
  if FilledFrom <> '' then FilledFrom := FilledFrom + #13#10;
  FilledFrom := FilledFrom + ExtractFileName(FileName);
  if Title <> '' then FilledFrom := FilledFrom + ' [' + Title + ']';
  if Note <> '' then FilledFrom := FilledFrom + ' ' + Note;
  // An empty or broken file must not look as if it filled the boxes.
  if Used = 0 then FilledFrom := FilledFrom + ' (nothing in it could be used: type the values)';
  Result := True;
end;

function ReadValuesFile(const FileName: String): Boolean;
begin
  Result := ReadValuesFileNote(FileName, '');
end;

// When no values file names the key file: exactly one *-aam-key*.json next to this setup is the key
// (the * after "key" also takes a browser-renamed copy such as x-aam-key (1).json).
procedure PickKeyFile();
var
  R: TFindRec;
  Src, One: String;
  N: Integer;
begin
  KeyFilesFound := 0;
  if KeyPage.Values[0] <> '' then Exit;
  Src := ExpandConstant('{src}');
  N := 0;
  if FindFirst(AddBackslash(Src) + '*-aam-key*.json', R) then
  begin
    try
      repeat
        if (R.Attributes and FILE_ATTRIBUTE_DIRECTORY) = 0 then
        begin
          N := N + 1;
          One := AddBackslash(Src) + R.Name;
        end;
      until not FindNext(R);
    finally
      FindClose(R);
    end;
  end;
  KeyFilesFound := N;
  if (N = 1) and (KeyProblem(One) = '') then KeyPage.Values[0] := One;
end;

procedure UpdateFillNote();
var
  T: String;
begin
  if FilledFrom <> '' then
    T := 'Filled from (check each page):' + #13#10 + FilledFrom
  else if KeyFile() <> '' then
    T := 'Found the key file ' + ExtractFileName(KeyFile()) + ' (no values file).'
  else
    T := 'No values files found: type the values by hand';
  // The key JSON does not hold the cloud storage name: say where it is (P304, Cloud Setup run on another PC).
  if (KeyFile() <> '') and (CloudBucket() = '') then
    T := T + #13#10 + 'Cloud Storage Name: type it. It is in AAM Cloud values.txt or in the Cloud Setup summary.';
  // No key file in the box: say why (P312).
  if (KeyFile() = '') and (KeyFilesFound > 1) then
    T := T + #13#10 + 'Cloud Key File: ' + IntToStr(KeyFilesFound) + ' key files (*-aam-key*.json) are next to setup. Choose the right one on the key page.'
  else if (KeyFile() = '') and (KeyNotFound <> '') then
    T := T + #13#10 + 'Cloud Key File: ' + KeyNotFound + ' is not next to setup. Copy it into the kit folder, next to setup, or choose it on the key page.';
  FillNote.Caption := T;
end;

// Last-write time of a file as two numbers (high, low). False when the file cannot be found.
function WriteTimeOf(const FileName: String; var Hi, Lo: LongWord): Boolean;
var
  R: TFindRec;
begin
  Result := False;
  if FindFirst(FileName, R) then
  begin
    try
      Hi := R.LastWriteTime.dwHighDateTime;
      Lo := R.LastWriteTime.dwLowDateTime;
      Result := True;
    finally
      FindClose(R);
    end;
  end;
end;

// True when file A was written after file B (false when equal or when a time cannot be read).
function IsNewerFile(const A, B: String): Boolean;
var
  AH, AL, BH, BL: LongWord;
begin
  Result := False;
  if not (WriteTimeOf(A, AH, AL) and WriteTimeOf(B, BH, BL)) then Exit;
  if AH <> BH then Result := AH > BH
  else Result := AL > BL;
end;

procedure PrefillFromFiles();
var
  Src, NasA, NasB: String;
begin
  Src := AddBackslash(ExpandConstant('{src}'));
  ReadValuesFile(Src + 'AAM Cloud values.txt');
  NasA := Src + 'AAM NAS values.txt';
  NasB := Src + 'NAS\AAM NAS values.txt';
  if FileExists(NasA) and FileExists(NasB) then
  begin
    // Two NAS files (an old one may be left over from another client): use the newer one by file time.
    // Equal times: the one in the NAS folder of the kit.
    if not (IsNewerFile(NasA, NasB) or IsNewerFile(NasB, NasA)) then
      // Same file time: neither is newer, so do not say "newer". The file in the NAS folder of the kit is used.
      ReadValuesFileNote(NasB, '(two NAS values files with the same time: AAM NAS values.txt from ' + ExtractFileDir(NasB) + ' was used)')
    else if IsNewerFile(NasA, NasB) then
      ReadValuesFileNote(NasA, '(the newer of two NAS values files; the older one, in the NAS folder, was not used)')
    else
      ReadValuesFileNote(NasB, '(the newer of two NAS values files, in the NAS folder; the older one was not used)');
  end
  else if FileExists(NasB) then
    ReadValuesFile(NasB)
  else
    ReadValuesFile(NasA);
  PickKeyFile();
  UpdateFillNote();
end;

procedure LoadValuesClick(Sender: TObject);
var
  F: String;
begin
  F := '';
  if GetOpenFileName('Choose a values file', F, ExpandConstant('{src}'),
    'Values files (*.txt)|*.txt|All files|*.*', 'txt') then
  begin
    if not ReadValuesFile(F) then
      MsgBox('Setup cannot read this file. Choose a file like "AAM Cloud values.txt" or "AAM NAS values.txt".', mbError, MB_OK);
    PickKeyFile();
    UpdateFillNote();
  end;
end;

function YesNoOf(B: Boolean): String;
begin
  if B then Result := 'Yes' else Result := 'No';
end;

#ifdef PrefillTest
// Test switch /DUMPPREFILL=<file>: write the filled boxes (never a password) and end setup. It exists only in a
// PrefillTest build (tools\installer_prefill_test.ps1). The shipped installer has no such switch.
procedure DumpPrefill(const FileName: String);
var
  T, Note, From: String;
begin
  Note := FillNote.Caption;
  StringChangeEx(Note, #13#10, ' | ', True);
  From := FilledFrom;
  StringChangeEx(From, #13#10, ' | ', True);
  T := 'Filled from=' + From + #13#10 +
    'Fill note=' + Note + #13#10 +
    'Firm Name=' + FirmName() + #13#10 +
    'Cloud Storage Name=' + CloudBucket() + #13#10 +
    'Folder In The Cloud Storage=' + CloudPrefix() + #13#10 +
    'Cloud Key File=' + KeyFile() + #13#10 +
    'Email Service=' + ProviderBox.Text + #13#10 +
    'Email Server Name=' + SmtpHost() + #13#10 +
    'Email Port=' + SmtpPortText() + #13#10 +
    'Email Account=' + SmtpUser() + #13#10 +
    'Sender Address=' + Sender() + #13#10 +
    'Alerts Go To=' + Alerts() + #13#10 +
    'Reports Go To=' + Reports() + #13#10 +
    'NAS Path=' + NasPath() + #13#10 +
    'NAS User=' + NasUser() + #13#10 +
    'NAS Shuts Down After Backup=' + YesNoOf(NasShutdownBox.Checked) + #13#10 +
    'NAS MAC Address=' + WakeMAC() + #13#10 +
    'NAS Broadcast Address=' + WakeBroadcast() + #13#10;
  // UTF-8, so that a test sees a non-ASCII value as it is (SaveStringToFile alone writes the ANSI code page).
  SaveStringToFile(FileName, UTF8Encode(T), False);
end;
#endif

procedure InitializeWizard();
var
  Img: String;
begin
  if UpgradeMode then
  begin
    // The upgrade replaces the files of the program the service runs, wherever that folder is.
    Img := ServiceImageFile();
    if Img <> '' then WizardForm.DirEdit.Text := ExtractFileDir(Img);
  end;
  // The question pages follow the install folder page: Welcome, Before You Start, Install Folder, the questions,
  // Checks Before Install, Ready To Install.
  FirmPage := CreateInputQueryPage(wpSelectDir, 'Firm And Cloud',
    'Firm name and the Google cloud storage.',
    'The firm name shows in email and on the dashboard. The cloud storage belongs to the client. You can leave the folder empty.');
  FirmPage.Add('Firm Name:', False);
  FirmPage.Add('Cloud Storage Name (small letters, digits, dashes):', False);
  FirmPage.Add('Folder In The Cloud Storage (optional, like backups/client1):', False);

  FillNote := TNewStaticText.Create(FirmPage);
  FillNote.Parent := FirmPage.Surface;
  FillNote.AutoSize := False;
  FillNote.WordWrap := True;
  FillNote.Width := FirmPage.SurfaceWidth;
  FillNote.Height := ScaleY(96);  // up to 6 lines: the heading, a line for each file (a long one takes two), the note on the cloud storage name
  FillNote.Top := FirmPage.Edits[2].Top + FirmPage.Edits[2].Height + ScaleY(14);
  LoadValuesBtn := TNewButton.Create(FirmPage);
  LoadValuesBtn.Parent := FirmPage.Surface;
  LoadValuesBtn.Caption := 'Load Values File...';
  LoadValuesBtn.Width := ScaleX(140);
  LoadValuesBtn.Height := ScaleY(26);
  LoadValuesBtn.Top := FillNote.Top + FillNote.Height + ScaleY(4);
  LoadValuesBtn.OnClick := @LoadValuesClick;

  // Mode 3 (reinstall on kept data): the only page. It sits right after the welcome page; the install folder page and the question pages are skipped in that mode.
  KeptPage := CreateOutputMsgPage(wpWelcome, 'Earlier Settings Found',
    'AAM Backup was installed here before, and its data was kept.',
    'Setup found the settings and the history of the earlier install. Setup keeps them.' + #13#10 + #13#10 +
    'Setup installs the program files again. Then it starts AAM Backup with those settings. Setup does not ask questions ' +
    'and does not change the settings. To change a setting later, use Settings on the dashboard.');

  SourcePage := CreateInputDirPage(FirmPage.ID, 'Source Folder',
    'The folder or drive to back up.',
    'Choose the source folder or drive (for example E:\). It must exist on the main server. You can change it later on the dashboard.',
    False, '');
  SourcePage.Add('');

  ModePage := CreateInputOptionPage(SourcePage.ID, 'Source Layout',
    'What does AAM Backup copy from the source?', '', True, False);
  ModePage.Add('Year folders only (FY 26-27, FY 27-28, ...)');
  ModePage.Add('The whole folder or drive');
  ModePage.Values[0] := True;

  KeyPage := CreateInputFilePage(ModePage.ID, 'Cloud Key',
    'The Google Cloud service-account key file.',
    'Select the key file (JSON). Setup reads the file and saves the key in encrypted form. Setup does not move or change the file.');
  KeyPage.Add('Cloud Key File:', 'Key files (*.json)|*.json|All files|*.*', '.json');

  ProxyPage := CreateInputQueryPage(KeyPage.ID, 'Internet',
    'Does the main server use a proxy to connect to the internet? (optional)',
    'Most main servers do not need a proxy. Leave it empty. If your office uses a proxy server, write it as http://host:port, for example http://proxy.office.local:3128.');
  ProxyPage.Add('Proxy (Optional):', False);

  CreateMailServerPage(ProxyPage.ID);

  MailPage := CreateInputQueryPage(MailSrvPage.ID, 'Email Account',
    'The account that sends alerts and reports.',
    'For Gmail, use an app password (16 letters). Do not use the account password. You can leave the sender address empty. Then setup uses the account.');
  MailPage.Add('Email Account (User Name):', False);
  MailPage.Add('App Password:', True);
  MailPage.Add('Sender Address (Optional):', False);

  RecipPage := CreateInputQueryPage(MailPage.ID, 'Email Recipients',
    'Who gets the email.',
    'Separate addresses with commas.');
  RecipPage.Add('Alerts Go To:', False);
  RecipPage.Add('Reports Go To (Optional):', False);

  DashPage := CreateInputQueryPage(RecipPage.ID, 'Dashboard Logins',
    'The Admin login for the dashboard.',
    'The Admin can use every page, also Settings, Users, Audit Trail and Restore. The Admin password must have at least {#MinPasswordLength} characters. ' +
    'After the install, the Admin can change the password and can make more Users on the Users page.');
  DashPage.Add('Admin Name:', False);
  DashPage.Add('Admin Password:', True);
  DashPage.Add('Admin Password Again:', True);
  DashPage.Values[0] := 'Admin';

  UserPage := CreateInputQueryPage(DashPage.ID, 'Dashboard User (Optional)',
    'A second login for staff who only look and press buttons.',
    'The login name is User. A User can see the Dashboard and Backup History, press Run Backup Now and Verify Now, and read Reports. ' +
    'A User cannot use Settings, Users, Audit Trail or Restore. To have no User login now, leave both boxes empty.');
  UserPage.Add('User Password (Optional):', True);
  UserPage.Add('User Password Again:', True);

  // The port has its own short page.
  PortPage := CreateInputQueryPage(UserPage.ID, 'Dashboard Port',
    'The port the dashboard listens on.',
    'Keep 8443, unless another program on the main server uses it. Use a number from 1024 to 65535.');
  PortPage.Add('Dashboard Port:', False);
  PortPage.Values[0] := '8443';

  TimesPage := CreateInputQueryPage(PortPage.ID, 'Backup Times',
    'When do the backups start, and how long can they run?',
    'The values are the usual ones. Press Next to keep them. Write a time as HH:MM (24 hours), for example 23:00. ' +
    'A time limit is a number of hours from 1 to 23. You can change all of this later in Settings on the dashboard.');
  TimesPage.Add('Cloud Backup Starts At:', False);
  TimesPage.Add('Cloud Time Limit (hours):', False);
  TimesPage.Add('NAS Backup Starts At (used only if you set a NAS):', False);
  TimesPage.Add('NAS Time Limit (hours):', False);
  TimesPage.Values[0] := '23:00';
  TimesPage.Values[1] := '7';
  TimesPage.Values[2] := '23:00';
  TimesPage.Values[3] := '3';

  WindowPage := CreateInputQueryPage(TimesPage.ID, 'Night Window And Reports',
    'AAM Backup stops a backup when the night window ends.',
    'Night Window Starts: a time from 18:00 to 23:30 in steps of 30 minutes. Night Window Ends: a time from 03:00 to 07:00 in steps of 30 minutes. ' +
    'The backup times above must be inside the window. You can change all of this later in Settings on the dashboard.');
  WindowPage.Add('Night Window Starts:', False);
  WindowPage.Add('Night Window Ends:', False);
  WindowPage.Values[0] := '23:00';
  WindowPage.Values[1] := '06:00';
  WeeklyBox := TNewCheckBox.Create(WindowPage);
  WeeklyBox.Parent := WindowPage.Surface;
  WeeklyBox.Top := WindowPage.Edits[1].Top + WindowPage.Edits[1].Height + ScaleY(14);
  WeeklyBox.Width := WindowPage.SurfaceWidth;
  WeeklyBox.Caption := 'Send The Weekly Report';
  WeeklyBox.Checked := True;
  MonthlyBox := TNewCheckBox.Create(WindowPage);
  MonthlyBox.Parent := WindowPage.Surface;
  MonthlyBox.Top := WeeklyBox.Top + WeeklyBox.Height + ScaleY(6);
  MonthlyBox.Width := WindowPage.SurfaceWidth;
  MonthlyBox.Caption := 'Send The Monthly Report';
  MonthlyBox.Checked := True;

  NasPage := CreateInputQueryPage(WindowPage.ID, 'NAS (Optional)',
    'A second copy on a network share (the NAS).',
    'To use no NAS, leave the path empty. Write the path like this: \\server\share\folder');
  NasPage.Add('NAS Path:', False);
  NasPage.Add('NAS User (for example server\aambackup):', False);
  NasPage.Add('NAS Password:', True);
  NasShutdownBox := TNewCheckBox.Create(NasPage);
  NasShutdownBox.Parent := NasPage.Surface;
  NasShutdownBox.Top := NasPage.Edits[2].Top + NasPage.Edits[2].Height + ScaleY(12);
  NasShutdownBox.Width := NasPage.SurfaceWidth;
  NasShutdownBox.Height := ScaleY(24);  // the default height cuts the text at high DPI; the test buttons sit below
  NasShutdownBox.Caption := 'Shut The NAS Down After Its Backup';
  NasShutdownBox.Checked := False;

  WakePage := CreateInputQueryPage(NasPage.ID, 'NAS Wake-Up (Optional)',
    'Wake the NAS before its backup (Wake-on-LAN).',
    'Leave both empty if the NAS is always on.');
  WakePage.Add('NAS MAC Address (for example 00:11:22:33:44:55):', False);
  WakePage.Add('NAS Broadcast Address (for example 192.168.1.255):', False);

  // The pre-install check page is the last page before the files are copied. First install: the whole preinstall
  // group with the answers so far. Upgrade and reinstall on kept data: the preinstall group only (ShouldSkipPage
  // lets it through).
  CreateCheckPage(WakePage.ID);
  CreateTestControls();
  WaitPage := CreateOutputProgressPage('Wait For The NAS', 'Setup asks the NAS every 5 seconds.');

  ReportPage := CreateOutputMsgMemoPage(wpInstalling, 'Install Report',
    'Result of the AAM Backup setup.',
    'The report is also saved in ' + ExpandConstant('{commonappdata}') + '\AAM.', '');
  ReportPage.RichEditViewer.Font.Name := 'Consolas';

  FilledFrom := '';
#ifdef PrefillTest
  if IsFirstInstallWizard() or (Trim(ExpandConstant('{param:DUMPPREFILL|}')) <> '') then PrefillFromFiles();
  if Trim(ExpandConstant('{param:DUMPPREFILL|}')) <> '' then
  begin
    DumpPrefill(ExpandFileName(Trim(ExpandConstant('{param:DUMPPREFILL|}'))));
    Abort;
  end;
#else
  if IsFirstInstallWizard() then PrefillFromFiles();
#endif

  // The test buttons may need more room than the pages have: make the whole wizard taller (once, for every page).
  if GrowBy > 0 then WizardForm.Height := WizardForm.Height + GrowBy;
end;

function IsWizardPage(PageID: Integer): Boolean;
begin
  Result := (PageID = FirmPage.ID) or (PageID = SourcePage.ID) or (PageID = ModePage.ID) or
    (PageID = KeyPage.ID) or (PageID = ProxyPage.ID) or (PageID = MailSrvPage.ID) or (PageID = MailPage.ID) or
    (PageID = RecipPage.ID) or (PageID = DashPage.ID) or (PageID = UserPage.ID) or (PageID = TimesPage.ID) or (PageID = WindowPage.ID) or (PageID = PortPage.ID) or (PageID = NasPage.ID) or (PageID = WakePage.ID) or
    (PageID = CheckPage.ID);
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := False;
  if PageID = KeptPage.ID then
    Result := not KeptMode
  else if (PageID = wpSelectDir) and (KeptMode or UpgradeMode) then
    Result := True  // B2: one page only; an upgrade keeps the folder the service uses
  else if (PageID = wpInfoBefore) and (not IsFirstInstallWizard()) then
    Result := True
  else if PageID = CheckPage.ID then
    Result := AnswersParam <> ''  // first install, upgrade and reinstall all show it (preinstall group); an answers file skips it
  else if IsWizardPage(PageID) and (UpgradeMode or KeptMode or (AnswersParam <> '')) then
    Result := True
  else if (PageID = WakePage.ID) and (NasPath() = '') then
    Result := True;
end;

function Fail(const Msg: String): Boolean;
begin
  MsgBox(Msg, mbError, MB_OK);
  Result := False;
end;

// ---------------------------------------------------------------- checks on Next (one block per page)

function CheckFirmPage(): String;
begin
  Result := '';
  if FirmName() = '' then
    Result := 'Type the firm name. It shows in email and on the dashboard.'
  else if Length(FirmName()) > 80 then
    Result := 'The firm name is too long. Use 80 characters at most.'
  else
  begin
    Result := BucketProblem(CloudBucket());
    if Result = '' then Result := PrefixProblem(CloudPrefix());
  end;
end;

function CheckMailServerPage(): String;
var
  Port: Integer;
begin
  Result := '';
  if SmtpHost() = '' then
    Result := 'Type the name of the email server, for example smtp.example.com. Your email provider or your IT person has it.'
  else if not ValidHostName(SmtpHost()) then
    Result := 'The email server name "' + SmtpHost() + '" is not valid. Use only letters, digits, dots and dashes, ' +
      'for example smtp.example.com. Do not use spaces. Do not type http://.'
  else
  begin
    Port := ParsePortText(SmtpPortText());
    if Port < 0 then
      Result := 'The email port must be a number from 1 to 65535. Use 587 (STARTTLS) or 465 (TLS).';
  end;
end;

function CheckMailPage(): String;
begin
  Result := '';
  if SmtpUser() = '' then
    Result := 'Type the email account that sends the email (for Gmail, the full address).'
  else if IsGmailHost() and (not ValidEmail(SmtpUser())) then
    Result := 'For Gmail, the account is the full address, for example name@gmail.com.'
  else if Trim(SmtpPassword()) = '' then
    Result := 'Type the app password of the email account. For Gmail, make one in the Google account: Security, App passwords.'
  else if (Sender() <> '') and (not ValidEmail(Sender())) then
    Result := 'The sender address "' + Sender() + '" is not an email address. Type it like name@example.com. Or leave it empty to use the account.'
  else if IsGmailHost() and (Sender() <> '') and (CompareText(Sender(), SmtpUser()) <> 0) then
    Result := 'Gmail sends email only as the account. Make the sender address the same as the account (' + SmtpUser() +
      '). Or leave it empty.'
  else if (Sender() = '') and (not ValidEmail(SmtpUser())) then
    Result := 'The email account "' + SmtpUser() + '" is not an email address, so setup needs a sender address. Type the ' +
      'sender address, for example alerts@example.com.';
end;

// GmailPasswordConfirmed: a Gmail app password has 16 letters. Anything else is probably the normal account
// password, which Gmail refuses; the user may still continue (the program only warns, as secrets does).
function GmailPasswordConfirmed(CurPageID: Integer): Boolean;
var
  Plain: String;
begin
  Result := True;
  if (CurPageID <> MailPage.ID) or (not IsGmailHost()) then Exit;
  Plain := SmtpPassword();
  StringChangeEx(Plain, ' ', '', True);
  if Length(Plain) <> 16 then
    Result := MsgBox('A Gmail app password has 16 letters, in four groups of four. Your password has ' +
      IntToStr(Length(Plain)) + ' letters. Gmail does not accept the normal account password.' + #13#10 + #13#10 +
      'Do you want to use this password?', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
end;

function CheckRecipPage(): String;
var
  Bad: String;
begin
  Result := '';
  if ListCount(Alerts()) = 0 then
    Result := 'Type at least one email address for alerts, for example name@example.com. Separate addresses with commas.'
  else
  begin
    Bad := FirstBadAddress(Alerts());
    if Bad <> '' then
      Result := '"' + Bad + '" in the alert list is not an email address. Write addresses like name@example.com, with commas between them.'
    else
    begin
      Bad := FirstBadAddress(Reports());
      if Bad <> '' then
        Result := '"' + Bad + '" in the report list is not an email address. Write addresses like name@example.com, with commas between them. Or leave the list empty.';
    end;
  end;
end;

// NameProblem follows password.CheckUserName: 1 to 40 characters; letters of any script, digits, spaces and . - _ '
// (letters beyond ASCII are accepted here; aam.exe checks them again).
function NameProblem(const N: String): String;
var
  I, C: Integer;
begin
  Result := '';
  if (Length(N) < 1) or (Length(N) > 40) then
    Result := 'The Admin name must have 1 to 40 characters.'
  else
    for I := 1 to Length(N) do
    begin
      C := Ord(N[I]);
      if not ((C > 127) or IsDigitC(C) or IsLowerC(C) or IsUpperC(C) or (C = 32) or (C = 46) or (C = 45) or (C = 95) or (C = 39)) then
      begin
        Result := 'The Admin name can have only letters, digits, spaces and the characters . - _ ' + #39;
        Exit;
      end;
    end;
end;

function CheckDashPage(CurPageID: Integer): String;
begin
  Result := '';
  if CurPageID = DashPage.ID then
  begin
    Result := NameProblem(AdminName());
    if Result <> '' then Exit;
    if Length(AdminPw()) < {#MinPasswordLength} then
      Result := 'The Admin password must have at least {#MinPasswordLength} characters. Use a longer one.'
    else if AdminPw() <> AdminPw2() then
      Result := 'The two Admin passwords are not the same. Type the same password in both boxes.'
    else if CompareText(AdminPw(), AdminName()) = 0 then
      Result := 'The Admin password must not be the same as the Admin name.'
    else if HasControlChar(AdminPw()) then
      Result := 'The Admin password must not have control characters.';
  end else
  begin
    if ViewerPw() <> ViewerPw2() then
      Result := 'The two User passwords are not the same. Type the same password in both boxes. Or clear both boxes.'
    else if (ViewerPw() <> '') and (Length(ViewerPw()) < {#MinPasswordLength}) then
      Result := 'The User password must have at least {#MinPasswordLength} characters. Or leave it empty.'
    else if (ViewerPw() <> '') and (ViewerPw() = AdminPw()) then
      Result := 'The User password must not be the same as the Admin password.'
    else if (ViewerPw() <> '') and (CompareText(AdminName(), 'User') = 0) then
      Result := 'The Admin name must not be "User" when there is a User login. Go back and choose a different Admin name.'
    else if HasControlChar(ViewerPw()) then
      Result := 'The User password must not have control characters.';
  end;
end;

// TimeMin returns the minutes of a time written HH:MM (two digits each, 00:00 to 23:59), or -1.
function TimeMin(const T: String): Integer;
var
  H, M: Integer;
begin
  Result := -1;
  if (Length(T) <> 5) or (Copy(T, 3, 1) <> ':') then Exit;
  if not (AllDigits(Copy(T, 1, 2)) and AllDigits(Copy(T, 4, 2))) then Exit;
  H := StrToInt(Copy(T, 1, 2));
  M := StrToInt(Copy(T, 4, 2));
  if (H > 23) or (M > 59) then Exit;
  Result := H * 60 + M;
end;

function HoursProblem(const Name, T: String): String;
var
  N: Integer;
begin
  Result := '';
  N := StrToIntDef(T, 0);
  if (not AllDigits(T)) or (Length(T) > 2) or (N < 1) or (N > 23) then
    Result := 'Type a number of hours from 1 to 23 for the ' + Name + ' time limit.';
end;

// Same limits as Settings: window.start 18:00 to 23:30, window.end 03:00 to 07:00, in steps of 30 minutes.
function CheckTimesPage(): String;
begin
  Result := '';
  if TimeMin(CloudTime()) < 0 then Result := 'Write the cloud backup time as HH:MM, from 00:00 to 23:59, for example 23:00.'
  else Result := HoursProblem('cloud', CloudHoursText());
  if Result <> '' then Exit;
  if TimeMin(NasTime()) < 0 then Result := 'Write the NAS backup time as HH:MM, from 00:00 to 23:59, for example 23:00.'
  else Result := HoursProblem('NAS', NasHoursText());
end;

function CheckWindowPage(): String;
var
  S, E: Integer;
begin
  Result := '';
  S := TimeMin(WinStart());
  E := TimeMin(WinEnd());
  if (S < 18 * 60) or (S > 23 * 60 + 30) or ((S mod 30) <> 0) then
    Result := 'Choose a start time from 18:00 to 23:30 in steps of 30 minutes, for example 23:00.'
  else if (E < 3 * 60) or (E > 7 * 60) or ((E mod 30) <> 0) then
    Result := 'Choose an end time from 03:00 to 07:00 in steps of 30 minutes, for example 06:00.';
end;

// InsideWindow: the night window always crosses midnight (start is later than end).
function InsideWindow(T: Integer): Boolean;
begin
  Result := (T >= TimeMin(WinStart())) or (T < TimeMin(WinEnd()));
end;

// Settings only warns when a backup starts outside the window; the wizard asks once.
function WindowConfirmed(CurPageID: Integer): Boolean;
var
  Bad: String;
begin
  Result := True;
  // The cloud time is checked on the night-window page. The NAS time is checked there only when a NAS path is
  // already typed (Back from a later page), else on the NAS page, which comes after the window page.
  if (CurPageID <> WindowPage.ID) and (CurPageID <> NasPage.ID) then Exit;
  Bad := '';
  if (CurPageID = WindowPage.ID) and (not InsideWindow(TimeMin(CloudTime()))) then Bad := 'The cloud backup time ' + CloudTime();
  if (NasPath() <> '') and (not InsideWindow(TimeMin(NasTime()))) then
  begin
    if Bad <> '' then Bad := Bad + ' and the NAS backup time ' + NasTime() else Bad := 'The NAS backup time ' + NasTime();
  end;
  if Bad <> '' then
    Result := MsgBox(Bad + ' is outside the night window (' + WinStart() + ' to ' + WinEnd() + '). The backup then gets time only until the window ends.' + #13#10 + #13#10 +
      'Do you want to continue?', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
end;

function CheckPortPage(): String;
var
  Port: Integer;
begin
  Result := '';
  Port := ParsePortText(DashPortText());
  if (Port < 1024) or (Port > 65535) then
    Result := 'The dashboard port must be a number from 1024 to 65535. The usual one is 8443.';
end;

function CheckNasPage(): String;
var
  Rest: String;
  Slashes, I: Integer;
  Server: String;
begin
  Result := '';
  if NasPath() = '' then
  begin
    if (NasUser() <> '') or (NasPassword() <> '') or NasShutdownBox.Checked then
      Result := 'Type the NAS path. Or clear the NAS user, the NAS password and the shutdown box.';
    Exit;
  end;
  Result := NasPathProblem(NasPath());
  if Result <> '' then Exit;
  Rest := Copy(NasPath(), 3, Length(NasPath()));
  Slashes := 0;
  for I := 1 to Length(Rest) do
    if Rest[I] = '\' then Slashes := Slashes + 1;
  Server := Copy(Rest, 1, Pos('\', Rest) - 1);
  if CompareText(Server, GetComputerNameString()) = 0 then
    Result := 'This path is on the main server. The backup must go to a different computer. Type the path of the NAS.'
  else if (not ModePage.Values[0]) and (Slashes < 2) then
    Result := 'AAM Backup copies the whole drive or folder. So the NAS path must have a folder below the share, for example \\nas\share\backup.'
  else if (NasUser() <> '') and (NasUserProblem(NasUser())) then
    Result := 'Write the NAS user as user or NASNAME\user. Use 104 characters at most. Do not use / : * ? " < > | @.'
  else if (NasUser() <> '') and (NasPassword() = '') then
    Result := 'Type the NAS password for the NAS user. Or clear the NAS user to use the Windows login.'
  else if (NasUser() = '') and (NasPassword() <> '') then
    Result := 'Type the NAS user for the NAS password. Type it like NASNAME\user.';
end;

function CheckWakePage(): String;
begin
  Result := '';
  if (WakeMAC() = '') <> (WakeBroadcast() = '') then
    Result := 'Type both the MAC address and the broadcast address, or neither.'
  else
  begin
    Result := MacProblem(WakeMAC());
    if Result = '' then Result := BroadcastProblem(WakeBroadcast());
  end;
end;

// Unusual mail ports are allowed, but only after the user confirms (587 and 465 are the normal ones).
function MailPortConfirmed(CurPageID: Integer): Boolean;
begin
  Result := True;
  if CurPageID = MailSrvPage.ID then
    if (SmtpPortValue() <> 587) and (SmtpPortValue() <> 465) then
      Result := MsgBox('Email servers use port 587 (STARTTLS) or 465 (TLS). ' +
        'Port ' + IntToStr(SmtpPortValue()) + ' is not usual.' + #13#10 + #13#10 + 'Do you want to use port ' + IntToStr(SmtpPortValue()) + '?',
        mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
end;

// TestFailConfirmed: a test that ended Failed does not stop the install, but the person must say so. Next asks once.
function TestFailConfirmed(CurPageID: Integer): Boolean;
var
  Slot: Integer;
  Name: String;
begin
  Result := True;
  Slot := -1;
  if CurPageID = KeyPage.ID then begin Slot := SlotCloud; Name := 'cloud'; end
  else if CurPageID = RecipPage.ID then begin Slot := SlotMail; Name := 'email'; end
  else if CurPageID = NasPage.ID then begin Slot := SlotNas; Name := 'NAS'; end
  else if CurPageID = WakePage.ID then
  begin
    if RState[SlotWake] = 'FAIL' then begin Slot := SlotWake; Name := 'NAS wake-up'; end
    else if RState[SlotShut] = 'FAIL' then begin Slot := SlotShut; Name := 'NAS shutdown'; end;
  end;
  if Slot < 0 then Exit;
  RefreshSlots();
  if RState[Slot] <> 'FAIL' then Exit;
  Result := MsgBox('The ' + Name + ' test failed:' + #13#10 + #13#10 + Sentence(RMsg[Slot]) + #13#10 + #13#10 +
    'You can continue. Setup then shows "Failed" in the install report, and you can fix it later in Settings on the dashboard. ' +
    'Or press No, change the values and test again.' + #13#10 + #13#10 + 'Do you want to continue?',
    mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
end;

function NextButtonClick(CurPageID: Integer): Boolean;
var
  Msg: String;
begin
  Result := True;
  Msg := '';
  if CurPageID = wpSelectDir then
  begin
    if (Copy(WizardDirValue, 1, 2) = '\\') or (Copy(WizardDirValue, 2, 1) <> ':') then
      Msg := 'Choose a folder on a local drive of the main server, for example C:\Program Files\AAM Backup. ' +
        'Do not use a network folder.';
    if Msg <> '' then begin Result := Fail(Msg); Exit; end;
  end;
  if CurPageID = FirmPage.ID then Msg := CheckFirmPage()
  else if CurPageID = SourcePage.ID then Msg := SourceProblem(SourcePath())
  else if CurPageID = KeyPage.ID then Msg := KeyProblem(KeyFile())
  else if CurPageID = ProxyPage.ID then Msg := ProxyProblem(ProxyText())
  else if CurPageID = MailSrvPage.ID then Msg := CheckMailServerPage()
  else if CurPageID = MailPage.ID then Msg := CheckMailPage()
  else if CurPageID = RecipPage.ID then Msg := CheckRecipPage()
  else if (CurPageID = DashPage.ID) or (CurPageID = UserPage.ID) then Msg := CheckDashPage(CurPageID)
  else if CurPageID = PortPage.ID then Msg := CheckPortPage()
  else if CurPageID = TimesPage.ID then Msg := CheckTimesPage()
  else if CurPageID = WindowPage.ID then Msg := CheckWindowPage()
  else if CurPageID = NasPage.ID then Msg := CheckNasPage()
  else if CurPageID = WakePage.ID then Msg := CheckWakePage();
  if CurPageID = CheckPage.ID then
  begin
    if CheckFailCount > 0 then
      Msg := 'Setup cannot continue. Number of checks that failed: ' + IntToStr(CheckFailCount) + '. Read "What To Do" ' +
        'under each Failed row. Fix the problem. Then press Check Again.';
  end;
  if Msg <> '' then Result := Fail(Msg)
  else if not MailPortConfirmed(CurPageID) then Result := False
  else if not GmailPasswordConfirmed(CurPageID) then Result := False
  else if not WindowConfirmed(CurPageID) then Result := False
  else if not TestFailConfirmed(CurPageID) then Result := False;
end;

// ---------------------------------------------------------------- answers file

procedure DeleteAnswersDir();
var
  F, Blank: String;
begin
  if (AnswersDir = '') or not DirExists(AnswersDir) then Exit;
  F := AnswersDir + '\answers.json';
  if FileExists(F) then
  begin
    // aam.exe zeroes and deletes the file when it reads it; this covers a run that never got that far.
    Blank := StringOfChar(' ', 4096);
    SaveStringToFile(F, Blank, False);
  end;
  if not DelTree(AnswersDir, True, True, True) then
    Log('WARNING: could not delete the answers folder ' + AnswersDir);
end;

// WriteAnswersFile creates a folder only Administrators (S-1-5-32-544) and SYSTEM (S-1-5-18) can open, then
// writes answers.json inside it, so the file inherits that ACL from its creation. The JSON is never logged.
function WriteAnswersFile(var FileName: String; var Err: String): Boolean;
var
  RC: Integer;
begin
  Result := False;
  AnswersDir := ExpandConstant('{tmp}\aam-answers');
  if not ForceDirectories(AnswersDir) then
  begin
    Err := 'setup could not create ' + AnswersDir;
    Exit;
  end;
  if not Exec(ExpandConstant('{sys}\icacls.exe'),
      '"' + AnswersDir + '" /inheritance:r /grant:r *S-1-5-32-544:(OI)(CI)F *S-1-5-18:(OI)(CI)F',
      '', SW_HIDE, ewWaitUntilTerminated, RC) or (RC <> 0) then
  begin
    Err := 'setup could not limit access to ' + AnswersDir + ' (icacls exit ' + IntToStr(RC) + ')';
    Exit;
  end;
  FileName := AnswersDir + '\answers.json';
  if not SaveStringToFile(FileName, BuildAnswersJson(), False) then
  begin
    Err := 'setup could not write ' + FileName;
    Exit;
  end;
  Result := True;
end;

// ---------------------------------------------------------------- dashboard address, ready list, finish page

// ConfiguredPort reads the dashboard port from the earlier config.toml (upgrade, reinstall on kept data): the
// first line `listen = "host:port"`. 8443 is the default and the answer when the file cannot be read.
function ConfiguredPort(): String;
var
  Data: AnsiString;
  S, L, V: String;
  P: Integer;
begin
  Result := '8443';
  if not LoadStringFromFile(ExpandConstant('{commonappdata}\AAM\config.toml'), Data) then Exit;
  S := String(Data);
  while TakeLine(S, L) do
  begin
    L := Trim(L);
    if (Copy(L, 1, 6) = 'listen') and (Pos('=', L) > 0) then
    begin
      V := Trim(Copy(L, Pos('=', L) + 1, Length(L)));
      StringChangeEx(V, '"', '', True);
      P := Length(V);
      while (P > 0) and (V[P] <> ':') do P := P - 1;
      if P > 0 then V := Copy(V, P + 1, Length(V));
      if (V <> '') and AllDigits(V) then Result := V;
      Exit;
    end;
  end;
end;

// DashboardUrl is the address the finish page opens: this main server, the port the program uses.
function DashboardUrl(Param: String): String;
begin
  if IsFirstInstallWizard() and (ParsePortText(DashPortText()) > 0) then
    Result := 'https://localhost:' + DashPortText() + '/'
  else
    Result := 'https://localhost:' + ConfiguredPort() + '/';
end;

// DashboardOffer: the finish page offers "Open The Dashboard" only when the install worked.
function DashboardOffer(): Boolean;
begin
  Result := InstallGood;
end;

function MaskedText(const S: String): String;
begin
  if S = '' then Result := 'not set' else Result := 'set (hidden)';
end;

function CloudSetText(): String;
begin
  Result := 'Cloud storage: ' + CloudBucket();
  if CloudPrefix() <> '' then Result := Result + ' (folder ' + CloudPrefix() + ')';
end;

// UpdateReadyMemo is the "Ready To Install" list: every answer, no password. Upgrade and reinstall show what setup does.
function UpdateReadyMemo(Space, NewLine, MemoUserInfoInfo, MemoDirInfo, MemoTypeInfo, MemoComponentsInfo,
  MemoGroupInfo, MemoTasksInfo: String): String;
var
  T, Ind, Slot, Mode, Sh: String;
  I: Integer;
  Order: array[0..4] of Integer;
begin
  Ind := Space;
  T := 'Install folder:' + NewLine + Ind + WizardDirValue + NewLine + NewLine;
  if UpgradeMode then
  begin
    T := T + 'Upgrade:' + NewLine +
      Ind + 'Setup keeps the settings, the history and the dashboard logins.' + NewLine +
      Ind + 'Setup stops AAM Backup, replaces the program files and starts it again.' + NewLine +
      Ind + 'If the new version does not stay running, setup puts the old version back.' + NewLine +
      Ind + 'The dashboard port stays ' + ConfiguredPort() + '.' + NewLine;
    Result := T;
    Exit;
  end;
  if KeptMode then
  begin
    T := T + 'Earlier settings and history are kept:' + NewLine +
      Ind + 'Setup installs the program files again and starts AAM Backup with those settings.' + NewLine;
    Result := T;
    Exit;
  end;
  if AnswersParam <> '' then
  begin
    T := T + 'Answers file:' + NewLine + Ind + AnswersParam + NewLine;
    Result := T;
    Exit;
  end;
  T := T + 'Firm:' + NewLine + Ind + FirmName() + NewLine + NewLine;
  if ModePage.Values[0] then Mode := 'year folders only' else Mode := 'the whole folder or drive';
  T := T + 'Source:' + NewLine + Ind + SourcePath() + ' (' + Mode + ')' + NewLine + NewLine;
  T := T + 'Cloud:' + NewLine + Ind + CloudSetText() + NewLine + Ind + 'Key file: ' + KeyFile() + NewLine;
  if ProxyText() <> '' then T := T + Ind + 'Proxy: ' + ProxyText() + NewLine;
  T := T + NewLine;
  T := T + 'Email:' + NewLine + Ind + 'Server: ' + SmtpHost() + ', port ' + SmtpPortText() + NewLine +
    Ind + 'Account: ' + SmtpUser() + ' (password ' + MaskedText(SmtpPassword()) + ')' + NewLine;
  if Sender() <> '' then T := T + Ind + 'Sender: ' + Sender() + NewLine;
  T := T + Ind + 'Alerts go to: ' + Alerts() + NewLine;
  if Trim(Reports()) <> '' then T := T + Ind + 'Reports go to: ' + Reports() + NewLine;
  T := T + NewLine;
  T := T + 'Backup times (night window ' + WinStart() + ' to ' + WinEnd() + '):' + NewLine +
    Ind + 'Cloud: every day at ' + CloudTime() + ', time limit ' + CloudHoursText() + ' hours' + NewLine;
  if NasPath() <> '' then
    T := T + Ind + 'NAS: every day at ' + NasTime() + ', time limit ' + NasHoursText() + ' hours' + NewLine;
  if WeeklyBox.Checked then Sh := 'on' else Sh := 'off';
  T := T + Ind + 'Weekly report: ' + Sh + NewLine;
  if MonthlyBox.Checked then Sh := 'on' else Sh := 'off';
  T := T + Ind + 'Monthly report: ' + Sh + NewLine + NewLine;
  T := T + 'Dashboard:' + NewLine + Ind + 'Port: ' + DashPortText() + NewLine +
    Ind + 'Admin: ' + AdminName() + ' (password ' + MaskedText(AdminPw()) + ')' + NewLine;
  if ViewerPw() <> '' then
    T := T + Ind + 'User: User (password ' + MaskedText(ViewerPw()) + ')' + NewLine
  else
    T := T + Ind + 'User: no User login now' + NewLine;
  T := T + NewLine;
  if NasPath() <> '' then
  begin
    T := T + 'NAS:' + NewLine + Ind + 'Path: ' + NasPath() + NewLine;
    if NasUser() <> '' then
      T := T + Ind + 'User: ' + NasUser() + ' (password ' + MaskedText(NasPassword()) + ')' + NewLine
    else
      T := T + Ind + 'Login: the Windows login of the main server' + NewLine;
    if WakeMAC() <> '' then
      T := T + Ind + 'Wake-on-LAN: MAC ' + WakeMAC() + ', broadcast ' + WakeBroadcast() + NewLine
    else
      T := T + Ind + 'Wake-on-LAN: not used' + NewLine;
    if NasShutdownBox.Checked then Sh := 'yes' else Sh := 'no';
    T := T + Ind + 'Shut the NAS down after its backup: ' + Sh + NewLine + NewLine;
  end else
    T := T + 'NAS:' + NewLine + Ind + 'No NAS. The backup goes to the cloud only.' + NewLine + NewLine;
  RefreshSlots();
  T := T + 'Tests in this setup:' + NewLine;
  Order[0] := SlotMail;
  Order[1] := SlotNas;
  Order[2] := SlotWake;
  Order[3] := SlotShut;
  Order[4] := SlotCloud;
  for I := 0 to 4 do
  begin
    Slot := SlotReportText(Order[I]);
    T := T + Ind + SlotLabel(Order[I]) + ': ' + Slot + NewLine;
  end;
  T := T + NewLine + 'Change any of these later in Settings on the dashboard.' + NewLine;
  Result := T;
end;

// TimesReportBlock lists the backup times chosen in the wizard, for the install report (first wizard install only).
function TimesReportBlock(): String;
var
  R: String;
begin
  Result := '';
  if not IsFirstInstallWizard() then Exit;
  R := '  Night window: ' + WinStart() + ' to ' + WinEnd() + #13#10 +
    '  Cloud: every day at ' + CloudTime() + ', time limit ' + CloudHoursText() + ' hours' + #13#10;
  if NasPath() <> '' then
    R := R + '  NAS: every day at ' + NasTime() + ', time limit ' + NasHoursText() + ' hours' + #13#10;
  if WeeklyBox.Checked then R := R + '  Weekly report: on' + #13#10 else R := R + '  Weekly report: off' + #13#10;
  if MonthlyBox.Checked then R := R + '  Monthly report: on' + #13#10 else R := R + '  Monthly report: off' + #13#10;
  Result := R;
end;

// ---------------------------------------------------------------- run aam.exe install

// The final report (plan 4.6) is assembled in RunAamInstall below: the head line, "Checks before install", "Install"
// (aam.exe's own report) and "What to do next". The same text is shown here and saved as the install-report file.
procedure ShowReport(const Text: String);
begin
  ReportPage.RichEditViewer.Lines.Text := Text;
end;

procedure RunAamInstall();
var
  Exe, Params, AnsFile, Err, TmpReport, TmpOut, Kept, Head: String;
  Output: AnsiString;
  RC: Integer;
  Ran: Boolean;
  Full, OutText: String;
begin
  Exe := ExpandConstant('{app}\{#MyAppExeName}');
  TmpReport := ExpandConstant('{tmp}\aam-report.txt');
  TmpOut := ExpandConstant('{tmp}\aam-output.txt');
  if UpgradeMode then
  begin
    // The NEW aam.exe from the staging folder runs the upgrade, so the new version's upgrade steps (start
    // check and rollback, owner reset) act on this upgrade; --bin-dir names the installed program folder (#58).
    Exe := ExpandConstant('{tmp}\aam-newbin\{#MyAppExeName}');
    Params := 'install --upgrade --quiet --new-bin "' + ExpandConstant('{tmp}\aam-newbin') + '" --bin-dir "' +
      ExpandConstant('{app}') + '" --report "' + TmpReport + '"';
  end
  else if KeptMode then
  begin
    // Reinstall on kept data (B2): the files were just copied to {app}; no answers, the settings on disk are
    // used. This branch re-creates the service, the task and the firewall rule.
    Params := 'install --quiet --report "' + TmpReport + '"';
  end
  else
  begin
    if AnswersParam <> '' then
      AnsFile := AnswersParam
    else if not WriteAnswersFile(AnsFile, Err) then
    begin
      DeleteAnswersDir();
      Log('Answers file not written: ' + Err);
      ShowReport('Setup could not give the settings to AAM Backup: ' + Err + #13#10 + #13#10 +
        'The program files are installed. Run "aam.exe install --answers <file>" as administrator (see RUNBOOK section 6).');
      Exit;
    end;
    Params := 'install --answers "' + AnsFile + '" --quiet --report "' + TmpReport + '"';
  end;

  // cmd /C "..." keeps aam.exe's output (the report and any error, no secrets) for the report page.
  try
    Ran := Exec(ExpandConstant('{cmd}'), '/C ""' + Exe + '" ' + Params + ' > "' + TmpOut + '" 2>&1"',
      '', SW_HIDE, ewWaitUntilTerminated, RC);
  finally
    DeleteAnswersDir();
  end;

  // The saved report is written after the text is complete (below), so it holds the same text as the page.
  Kept := '';
  if ForceDirectories(ExpandConstant('{commonappdata}\AAM')) then
  begin
    if UpgradeMode then
      Kept := ExpandConstant('{commonappdata}\AAM\upgrade-report-') + GetDateTimeString('yyyymmdd-hhnnss', #0, #0) + '.txt'
    else
      Kept := ExpandConstant('{commonappdata}\AAM\install-report-') + GetDateTimeString('yyyymmdd-hhnnss', #0, #0) + '.txt';
  end;

  Output := '';
  if not LoadStringFromFile(TmpOut, Output) then
    if not LoadStringFromFile(TmpReport, Output) then Output := '';

  if not Ran then
  begin
    Head := 'Setup could not start aam.exe: ' + SysErrorMessage(RC);
    RC := -1;
  end
  else if RC = 0 then
  begin
    InstallGood := True;
    Head := 'AAM Backup is installed.';
    if KeptMode then Head := Head + ' Setup kept the earlier settings and history.';
  end
  else if UpgradeMode then
  begin
    // S1: after an automatic rollback the old files are back in place, so the .prev copies are not the story.
    Head := 'aam.exe install --upgrade ended with exit code ' + IntToStr(RC) + '. Read the report below. ';
    if Pos('Setup installed the previous version again', String(Output)) > 0 then
      Head := Head + 'The new version did not stay running. Setup installed the previous version again and it runs now. ' +
        'Fix the cause that the report names. Then run this setup again.'
    else if Pos('Setup did not swap any file', String(Output)) > 0 then
      Head := Head + 'Setup did not change the program files and started AAM Backup again. ' +
        'Fix the cause that the report names. Then run this setup again.'
    else
      Head := Head + 'If the upgrade stopped before the end, setup keeps the previous program files as aam.exe.prev and ' +
        'rclone.exe.prev in ' + ExpandConstant('{app}') + '.';
  end
  else if (not UpgradeMode) and (ServiceImageFile() = '') then
  begin
    // No Windows service exists, so nothing runs and there is no dashboard. Say so plainly.
    InstallNoService := True;
    FailedStepName := FailedStepFromReport(String(Output));
    Head := 'AAM Backup is NOT installed. The install did not finish: aam.exe install ended with exit code ' +
      IntToStr(RC) + '. No Windows service was made, so AAM Backup does not run and there is no dashboard. ';
    if FailedStepName <> '' then
      Head := Head + 'The step that failed: ' + FailedStepName + '. ';
    Head := Head + 'Read the report below. Fix the cause. Then run this setup again.';
  end
  else if KeptMode then
    Head := 'aam.exe install ended with exit code ' + IntToStr(RC) + '. The program files are installed and setup ' +
      'kept the earlier settings and history. Read the report below. Fix the cause. Then run this setup again.'
  else if FileExists(ExpandConstant('{commonappdata}\AAM\config.toml')) then
    Head := 'aam.exe install ended with exit code ' + IntToStr(RC) + '. AAM Backup is installed with these settings. ' +
      'Read the report below. Fix the cause on the dashboard. Or run "aam.exe install --answers <file>" as administrator.'
  else
    Head := 'aam.exe install ended with exit code ' + IntToStr(RC) + '. The program files are installed but setup did not finish. ' +
      'Read the report below. Correct the cause. Then run this setup again.';
  if Kept <> '' then Head := Head + #13#10 + 'Report saved: ' + Kept;
  Log(Head);
  Log('aam.exe install exit code: ' + IntToStr(RC));
  OutText := String(Output);
  if (OutText <> '') and (Copy(OutText, Length(OutText), 1) <> #10) then OutText := OutText + #13#10;
  Full := Head + #13#10 + #13#10;
  if ChecksReportBlock() <> '' then Full := Full + 'Checks Before Install' + #13#10 + ChecksReportBlock() + #13#10;
  if TimesReportBlock() <> '' then Full := Full + 'Backup Times' + #13#10 + TimesReportBlock() + #13#10;
  Full := Full + 'Install' + #13#10 + OutText + #13#10 + 'What To Do Next' + #13#10 + NextStepsBlock(Ran and (RC = 0));
  if (Kept <> '') and (not SaveStringToFile(Kept, Full, False)) then
    Log('WARNING: could not save the install report ' + Kept);
  ShowReport(Full);
end;

procedure CurPageChanged(CurPageID: Integer);
begin
  if CurPageID = wpFinished then
  begin
    if InstallGood then
      WizardForm.FinishedLabel.Caption := 'AAM Backup is installed and runs. Setup saved the report in ' +
        ExpandConstant('{commonappdata}') + '\AAM. To open the dashboard now, keep the tick and press Finish. ' +
        'The browser can warn about the certificate. This is normal: choose Advanced, then continue to the site.'
    else if InstallNoService then
    begin
      WizardForm.FinishedHeadingLabel.Caption := 'AAM Backup Is Not Installed';
      WizardForm.FinishedLabel.Caption := 'The install did not finish. AAM Backup does not run and there is no dashboard.';
      if FailedStepName <> '' then
        WizardForm.FinishedLabel.Caption := WizardForm.FinishedLabel.Caption + ' The step that failed: ' + FailedStepName + '.';
      WizardForm.FinishedLabel.Caption := WizardForm.FinishedLabel.Caption + ' Read the install report that setup showed and saved in ' +
        ExpandConstant('{commonappdata}') + '\AAM. Fix the cause. Then run this setup again.';
    end
    else
      WizardForm.FinishedLabel.Caption := 'Setup did not finish without a problem. Read the install report that setup showed and saved in ' +
        ExpandConstant('{commonappdata}') + '\AAM. Fix the cause. Then run this setup again.';
  end;
  if CurPageID = CheckPage.ID then RunCheckPage()
  else if CurPageID = WakePage.ID then UpdateShutButtons();
  if IsFirstInstallWizard() then RefreshSlots();
end;

// While the wizard waits for the NAS, Cancel stops the wait and not the setup.
procedure CancelButtonClick(CurPageID: Integer; var Cancel, Confirm: Boolean);
begin
  if WaitActive then
  begin
    WaitCancelled := True;
    Cancel := False;
    Confirm := False;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then RunAamInstall();
end;

procedure DeinitializeSetup();
begin
  DeleteAnswersDir();
end;
