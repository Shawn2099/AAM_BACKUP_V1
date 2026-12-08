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
#define RcloneExe AddBackslash(SourcePath) + "..\third_party\rclone\v1.76.0\rclone.exe"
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
DisableDirPage=auto
DisableProgramGroupPage=yes
DefaultGroupName={#MyAppName}
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputBaseFilename=AAMBackupSetup-{#MyAppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Files]
; First install: straight into {app}.
Source: "{#DistDir}\aam.exe"; DestDir: "{app}"; Flags: ignoreversion; Check: not IsUpgrade
Source: "{#RcloneExe}"; DestDir: "{app}"; Flags: ignoreversion; Check: not IsUpgrade
Source: "{#DistDir}\THIRD_PARTY_LICENSES.txt"; DestDir: "{app}"; Flags: ignoreversion skipifsourcedoesntexist; Check: not IsUpgrade
; Upgrade: staged. The running service keeps {app}\aam.exe until `aam install --upgrade` swaps the files.
Source: "{#DistDir}\aam.exe"; DestDir: "{tmp}\aam-newbin"; Flags: ignoreversion; Check: IsUpgrade
Source: "{#RcloneExe}"; DestDir: "{tmp}\aam-newbin"; Flags: ignoreversion; Check: IsUpgrade
Source: "{#DistDir}\THIRD_PARTY_LICENSES.txt"; DestDir: "{tmp}\aam-newbin"; Flags: ignoreversion skipifsourcedoesntexist; Check: IsUpgrade
; The check page and the test buttons run `aam.exe check` before anything is installed. These two lines are only
; extracted (ExtractTemporaryFile) into {tmp}, side by side, because `aam check` finds rclone.exe next to aam.exe.
Source: "{#DistDir}\aam.exe"; Flags: dontcopy
Source: "{#RcloneExe}"; Flags: dontcopy

[Icons]
Name: "{group}\Restore AAM Backup"; Filename: "{app}\{#MyAppExeName}"; Parameters: "restore"
Name: "{group}\Uninstall {#MyAppName}"; Filename: "{uninstallexe}"

[UninstallRun]
Filename: "{app}\{#MyAppExeName}"; Parameters: "uninstall --keep-data"; Flags: runhidden waituntilterminated; RunOnceId: "AamUninstall"

[Code]
// Windows' own millisecond clock, for the 3-minute waits of the NAS tests (a system call, nothing is shipped).
function GetTickCount(): Cardinal;
external 'GetTickCount@kernel32.dll stdcall';

var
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
    Result := 'Enter the cloud bucket name. It is the name of the bucket in the Google Cloud console (Cloud Storage, Buckets).';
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
    Result := 'The bucket name "' + B + '" is not valid. A bucket name has 3 to 63 characters. It can have small letters, digits, ' +
      'dashes, dots and underscores. It cannot have spaces or capital letters. It must start and end with a letter or a digit. ' +
      'Copy the name from the Google Cloud console.';
end;

function PrefixProblem(const P: String): String;
begin
  Result := '';
  if P = '' then Exit;
  if (Length(P) > 200) or HasControlChar(P) or (Pos('\', P) > 0) or (Copy(P, 1, 1) = '/') or
     (Copy(P, Length(P), 1) = '/') or (Pos('/../', '/' + P + '/') > 0) or (Pos('//', P) > 0) then
    Result := 'The folder in the bucket "' + P + '" is not valid. Write it like backups/client1. Use forward slashes only. ' +
      'Do not put a slash at the start or at the end. Do not use "..". Use 200 characters at most. To use the bucket root, leave it empty.';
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
      Result := 'The NAS path has an empty part. Write it like \\nas\share\backup. Use one backslash between the parts. Do not put a backslash at the end.';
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

function FirmName(): String;      begin Result := Trim(FirmPage.Values[0]); end;
function CloudBucket(): String;   begin Result := Trim(FirmPage.Values[1]); end;
function CloudPrefix(): String;   begin Result := Trim(FirmPage.Values[2]); end;
function SourcePath(): String;
begin
  Result := Trim(SourcePage.Values[0]);
  // The program wants E:\ for a drive and E:\Data (no closing backslash) for a folder.
  if (Length(Result) > 3) and (Copy(Result, Length(Result), 1) = '\') then
    Result := Copy(Result, 1, Length(Result) - 1);
end;
function KeyFile(): String;       begin Result := Trim(KeyPage.Values[0]); end;
function ProxyText(): String;     begin Result := Trim(ProxyPage.Values[0]); end;
function SmtpHost(): String;      begin Result := Trim(HostEdit.Text); end;
function SmtpPortText(): String;  begin Result := Trim(PortBox.Text); end;
function SmtpUser(): String;      begin Result := Trim(MailPage.Values[0]); end;
function SmtpPassword(): String;  begin Result := MailPage.Values[1]; end;
function Sender(): String;        begin Result := Trim(MailPage.Values[2]); end;
function Alerts(): String;        begin Result := RecipPage.Values[0]; end;
function Reports(): String;       begin Result := RecipPage.Values[1]; end;
function AdminPw(): String;       begin Result := DashPage.Values[0]; end;
function AdminPw2(): String;      begin Result := DashPage.Values[1]; end;
function ViewerPw(): String;      begin Result := DashPage.Values[2]; end;
function ViewerPw2(): String;     begin Result := DashPage.Values[3]; end;
function DashPortText(): String;  begin Result := Trim(PortPage.Values[0]); end;
function NasPath(): String;       begin Result := Trim(NasPage.Values[0]); end;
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
  JAddStr(J, 'admin_password', AdminPw());
  JAddStrOpt(J, 'viewer_password', ViewerPw());
  Listen := '';
  if DashPortText() <> '8443' then Listen := '0.0.0.0:' + DashPortText();
  JAddStrOpt(J, 'dashboard_listen', Listen);
  if NasPath() <> '' then
  begin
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
  MailSrvPage := CreateCustomPage(AfterID, 'Email server',
    'Which email server sends the alerts and reports?');

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.Caption := 'Email service:';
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
  L.Caption := 'Email server name:';
  L.Top := ProviderBox.Top + ProviderBox.Height + ScaleY(12);
  HostEdit := TNewEdit.Create(MailSrvPage);
  HostEdit.Parent := MailSrvPage.Surface;
  HostEdit.Top := L.Top + L.Height + ScaleY(4);
  HostEdit.Width := MailSrvPage.SurfaceWidth;

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.Caption := 'Port (587 uses STARTTLS, 465 uses TLS):';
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
  if Id = 'admin' then Result := 'Administrator rights'
  else if Id = 'windows' then Result := 'Windows version'
  else if Id = 'disk' then Result := 'Free disk space'
  else if Id = 'port' then Result := 'Dashboard port'
  else if Id = 'source' then Result := 'Source folder'
  else if Id = 'clock' then Result := 'Clock'
  else if Id = 'longpaths' then Result := 'Long paths'
  else if Id = 'vss' then Result := 'Volume Shadow Copy service';
end;

function StateWord(const State: String): String;
begin
  Result := State;
  if State = 'NOT_TESTED' then Result := 'NOT TESTED';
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
  Result := PadRight(CheckLabel(Id), 28) + StateWord(State);
  if Msg <> '' then Result := Result + '  ' + Msg;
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
      CheckSummary.Caption := 'The checks did not run (' + Reason + '). To try again, press Check again. To continue, press Next. ' +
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
        if (Fix <> '') and (State <> 'PASS') then MemoText := MemoText + '    What to do: ' + Fix + #13#10;
      end;
    CheckMemo.Text := MemoText;
    if CheckFailCount > 0 then
    begin
      CheckSummary.Font.Color := clMaroon;
      CheckSummary.Caption := 'Setup cannot continue. Number of problems to fix first: ' + IntToStr(CheckFailCount) + '. Read ' +
        '"What to do" under each FAIL. Fix the problem. Then press Check again.';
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
  else if St = 'SKIP' then Result := 'Skipped. The install report says "not tested".'
  else if St = 'CANCEL' then Result := 'Stopped. The install report says "not tested".'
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
        W := WaitForNas(AnsFile, 'Wait for the NAS to wake up', True, Secs, Reason);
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
    MsgBox('Tick "Shut the NAS down after its backup" on the NAS page. Tick "Shut down the NAS now to do this test. Make sure that no one uses it." ' +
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
        W := WaitForNas(AnsFile, 'Wait for the NAS to turn off', False, Secs, Reason);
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
  SkipBtn[Slot].Caption := 'Skip this test';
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
  CheckPage := CreateCustomPage(AfterID, 'Checks before install',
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
  CheckAgainBtn.Caption := 'Check again';
  CheckAgainBtn.Width := ScaleX(110);
  CheckAgainBtn.Height := ScaleY(25);
  CheckAgainBtn.Left := 0;
  CheckAgainBtn.Top := CheckPage.SurfaceHeight - ScaleY(28);
  CheckAgainBtn.Anchors := [akLeft, akBottom];
  CheckAgainBtn.OnClick := @CheckAgainClick;
end;

procedure CreateTestControls();
var
  B: Integer;
  W: TNewStaticText;
begin
  // Cloud: below the key file edit.
  B := AddTestRow(KeyPage, SlotCloud, KeyPage.Edits[0].Top + KeyPage.Edits[0].Height + ScaleY(20), 'Test cloud');
  TestBtn[SlotCloud].OnClick := @TestCloudClick;
  SkipBtn[SlotCloud].OnClick := @SkipCloudClick;

  // Mail: below the two address edits.
  B := AddTestRow(RecipPage, SlotMail, RecipPage.Edits[1].Top + RecipPage.Edits[1].Height + ScaleY(20), 'Send test email');
  TestBtn[SlotMail].OnClick := @TestMailClick;
  SkipBtn[SlotMail].OnClick := @SkipMailClick;

  // NAS: below the shutdown box.
  B := AddTestRow(NasPage, SlotNas, NasShutdownBox.Top + NasShutdownBox.Height + ScaleY(10), 'Test NAS');
  TestBtn[SlotNas].OnClick := @TestNasClick;
  SkipBtn[SlotNas].OnClick := @SkipNasClick;

  // Wake-up and shutdown: below the two edits.
  B := AddTestRow(WakePage, SlotWake, WakePage.Edits[1].Top + WakePage.Edits[1].Height + ScaleY(14), 'Test wake-up');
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
  W.Caption := 'WARNING: The shutdown test shuts down the NAS. Do this test only if you use "Shut the NAS down after ' +
    'its backup". The test runs only if you tick the box.';
  WakeShutTick := TNewCheckBox.Create(WakePage);
  WakeShutTick.Parent := WakePage.Surface;
  WakeShutTick.Left := 0;
  WakeShutTick.Top := W.Top + W.Height + ScaleY(2);
  WakeShutTick.Width := WakePage.SurfaceWidth;
  WakeShutTick.Caption := 'Shut down the NAS now to do this test. Make sure that no one uses it.';
  WakeShutTick.Checked := False;
  WakeShutTick.OnClick := @WakeShutTickClick;
  B := AddTestRow(WakePage, SlotShut, WakeShutTick.Top + WakeShutTick.Height + ScaleY(6), 'Test shutdown');
  TestBtn[SlotShut].OnClick := @TestShutClick;
  SkipBtn[SlotShut].OnClick := @SkipShutClick;
  TestBtn[SlotShut].Enabled := False;
  ResLabel[SlotShut].Caption := 'Not tested. To do this test, tick "Shut the NAS down after its backup" on the NAS page. Tick "Shut down the NAS now to do this test. Make sure that no one uses it." above. ' +
    'Or skip the test.';
end;

// ---- the report parts

function SlotLabel(Slot: Integer): String;
begin
  Result := '';
  if Slot = SlotCloud then Result := 'Cloud key, bucket, write'
  else if Slot = SlotMail then Result := 'Mail trial'
  else if Slot = SlotNas then Result := 'NAS login and write'
  else if Slot = SlotWake then Result := 'Wake-on-LAN'
  else if Slot = SlotShut then Result := 'NAS shutdown';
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
  Result := 'NOT TESTED (not run)';
  if St = 'PASS' then Result := JoinText('PASS ', RMsg[Slot])
  else if St = 'WARN' then Result := JoinText('WARN ', RMsg[Slot])
  else if St = 'FAIL' then Result := 'FAILED, continued: ' + RMsg[Slot]
  else if St = 'NOTT' then Result := 'NOT TESTED (' + RMsg[Slot] + ')'
  else if St = 'SKIP' then Result := 'NOT TESTED (skipped)'
  else if St = 'CANCEL' then Result := 'NOT TESTED (stopped while waiting)'
  else if St = 'STALE' then Result := 'NOT TESTED (the values changed after the test)'
  else if (Slot <> SlotCloud) and (Slot <> SlotMail) and (NasPath() = '') then Result := 'NOT TESTED (no NAS chosen)'
  else if (Slot = SlotWake) and (WakeMAC() = '') then Result := 'NOT TESTED (not set)'
  else if (Slot = SlotShut) and (not NasShutdownBox.Checked) then Result := 'NOT TESTED (not chosen)';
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
  if Slot = SlotCloud then Result := 'On the dashboard, open Settings. In the section "Check the connections", press "Check now".'
  else if Slot = SlotMail then Result := 'On the dashboard, open Settings. In the section "Check the connections", press "Send test email".'
  else if Slot = SlotNas then Result := 'On the dashboard, open Settings. In the section "Check the connections", press "Check now".'
  else if Slot = SlotWake then Result := 'Look at Status the next morning. The first nightly backup shows if the wake-up works.'
  else if Slot = SlotShut then Result := 'Look at Status the next morning. The first nightly backup shows if the shutdown works.';
end;

procedure AddStep(var Text: String; var N: Integer; const Line: String);
begin
  N := N + 1;
  Text := Text + '  ' + IntToStr(N) + '. ' + Line + #13#10;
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
  if not Good then
    AddStep(Result, N, 'Read the install report above. Fix the problem that it names. Then run this setup again.');
  Line := 'Open https://' + GetComputerNameString() + ':' + Port + '/ and log in as admin.';
  if not IsFirstInstallWizard() then Line := Line + ' (The port is the one set earlier.)';
  AddStep(Result, N, Line);
  S := PreWarnFixes;
  while TakeLine(S, L) do AddStep(Result, N, L);
  if (PreReason <> '') and (AnswersParam = '') then
    AddStep(Result, N, 'The checks before the install did not run (' + PreReason + '). On the dashboard, open Settings and press "Check now".');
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
  AddStep(Result, N, 'On Status, press "Run backup now" and watch the first backup.');
end;

procedure InitializeWizard();
begin
  FirmPage := CreateInputQueryPage(wpWelcome, 'Firm and cloud',
    'Firm name and the Google Cloud Storage bucket.',
    'The firm name shows in email and on the dashboard. The bucket belongs to the client. You can leave the folder in the bucket empty.');
  FirmPage.Add('Firm name:', False);
  FirmPage.Add('Cloud bucket name (small letters, digits, dashes):', False);
  FirmPage.Add('Folder in the bucket (optional, like backups/client1):', False);

  // Mode 3 (reinstall on kept data): the only page. Created after FirmPage so it sits right after the welcome page (Inno puts a page
  // directly after the one it names), and before the check page Z2 adds at the end of the chain.
  KeptPage := CreateOutputMsgPage(wpWelcome, 'Earlier settings found',
    'AAM Backup was installed here before, and its data was kept.',
    'Setup found the settings and the history of the earlier install. Setup keeps them.' + #13#10 + #13#10 +
    'Setup installs the program files again. Then it starts AAM Backup with those settings. Setup does not ask questions ' +
    'and does not change the settings. To change a setting later, use Settings on the dashboard.');

  SourcePage := CreateInputDirPage(FirmPage.ID, 'Source folder',
    'The folder or drive to back up.',
    'Choose the source folder or drive (for example E:\). It must exist on the main server. You can change it later on the dashboard.',
    False, '');
  SourcePage.Add('');

  ModePage := CreateInputOptionPage(SourcePage.ID, 'Source layout',
    'What does AAM Backup copy from the source?', '', True, False);
  ModePage.Add('Year folders only (FY 26-27, FY 27-28, ...)');
  ModePage.Add('The whole folder or drive');
  ModePage.Values[0] := True;

  KeyPage := CreateInputFilePage(ModePage.ID, 'Cloud key',
    'The Google Cloud service-account key file.',
    'Select the key file (JSON). Setup reads the file and saves the key in encrypted form. Setup does not move or change the file.');
  KeyPage.Add('Key file:', 'Key files (*.json)|*.json|All files|*.*', '.json');

  ProxyPage := CreateInputQueryPage(KeyPage.ID, 'Internet',
    'Does the main server use a proxy to connect to the internet? (optional)',
    'Most main servers do not need a proxy. Leave it empty. If your office uses a proxy server, write it as http://host:port, for example http://proxy.office.local:3128.');
  ProxyPage.Add('Proxy (optional):', False);

  CreateMailServerPage(ProxyPage.ID);

  MailPage := CreateInputQueryPage(MailSrvPage.ID, 'Email account',
    'The account that sends alerts and reports.',
    'For Gmail, use an app password (16 letters). Do not use the account password. You can leave the sender address empty. Then setup uses the account.');
  MailPage.Add('Email account (user name):', False);
  MailPage.Add('App password:', True);
  MailPage.Add('Sender address (optional):', False);

  RecipPage := CreateInputQueryPage(MailPage.ID, 'Email recipients',
    'Who gets the email.',
    'Separate addresses with commas.');
  RecipPage.Add('Alerts go to:', False);
  RecipPage.Add('Reports go to (optional):', False);

  DashPage := CreateInputQueryPage(RecipPage.ID, 'Dashboard logins',
    'Passwords for the dashboard.',
    'The Admin password is necessary. It must have at least {#MinPasswordLength} characters. The User login is optional. A User can see the dashboard, run a backup and run a check. To have no User login, leave it empty.');
  DashPage.Add('Admin password:', True);
  DashPage.Add('Admin password again:', True);
  DashPage.Add('User Password (Optional):', True);
  DashPage.Add('User Password Again:', True);

  // The port has its own short page: five edits do not fit on one page.
  PortPage := CreateInputQueryPage(DashPage.ID, 'Dashboard port',
    'The port the dashboard listens on.',
    'Keep 8443, unless another program on the main server uses it. Use a number from 1024 to 65535.');
  PortPage.Add('Dashboard port:', False);
  PortPage.Values[0] := '8443';

  NasPage := CreateInputQueryPage(PortPage.ID, 'NAS (optional)',
    'A second copy on a network share (the NAS).',
    'To use no NAS, leave the path empty. Write the path like this: \\server\share\folder');
  NasPage.Add('NAS path:', False);
  NasPage.Add('NAS user (for example server\aambackup):', False);
  NasPage.Add('NAS password:', True);
  NasShutdownBox := TNewCheckBox.Create(NasPage);
  NasShutdownBox.Parent := NasPage.Surface;
  NasShutdownBox.Top := NasPage.Edits[2].Top + NasPage.Edits[2].Height + ScaleY(12);
  NasShutdownBox.Width := NasPage.SurfaceWidth;
  NasShutdownBox.Caption := 'Shut the NAS down after its backup';
  NasShutdownBox.Checked := False;

  WakePage := CreateInputQueryPage(NasPage.ID, 'NAS wake-up (optional)',
    'Wake the NAS before its backup (Wake-on-LAN).',
    'Leave both empty if the NAS is always on.');
  WakePage.Add('NAS network card MAC address (for example 00:11:22:33:44:55):', False);
  WakePage.Add('Broadcast address (for example 192.168.1.255):', False);

  // The pre-install check page is the last page before the files are copied. First install: the whole preinstall
  // group with the answers so far. Upgrade and reinstall on kept data: the preinstall group only (ShouldSkipPage
  // lets it through).
  CreateCheckPage(WakePage.ID);
  CreateTestControls();
  WaitPage := CreateOutputProgressPage('Wait for the NAS', 'Setup asks the NAS every 5 seconds.');

  ReportPage := CreateOutputMsgMemoPage(wpInstalling, 'Install report',
    'Result of the AAM Backup setup.',
    'The report is also saved in ' + ExpandConstant('{commonappdata}') + '\AAM.', '');
  ReportPage.RichEditViewer.Font.Name := 'Consolas';

  // The test buttons may need more room than the pages have: make the whole wizard taller (once, for every page).
  if GrowBy > 0 then WizardForm.Height := WizardForm.Height + GrowBy;
end;

function IsWizardPage(PageID: Integer): Boolean;
begin
  Result := (PageID = FirmPage.ID) or (PageID = SourcePage.ID) or (PageID = ModePage.ID) or
    (PageID = KeyPage.ID) or (PageID = ProxyPage.ID) or (PageID = MailSrvPage.ID) or (PageID = MailPage.ID) or
    (PageID = RecipPage.ID) or (PageID = DashPage.ID) or (PageID = PortPage.ID) or (PageID = NasPage.ID) or (PageID = WakePage.ID) or
    (PageID = CheckPage.ID);
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := False;
  if PageID = KeptPage.ID then
    Result := not KeptMode
  else if (PageID = wpSelectDir) and KeptMode then
    Result := True  // B2: one page only; the files go to the default folder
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
    Result := 'The sender address "' + Sender() + '" is not an email address. Write it like name@example.com. Or leave it empty to use the account.'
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

function CheckDashPage(): String;
begin
  Result := '';
  if Length(AdminPw()) < {#MinPasswordLength} then
    Result := 'The admin password must have at least {#MinPasswordLength} characters. Use a longer one.'
  else if AdminPw() <> AdminPw2() then
    Result := 'The two admin passwords are not the same. Type the same password in both boxes.'
  else if ViewerPw() <> ViewerPw2() then
    Result := 'The two User passwords are not the same. Type the same password in both boxes. Or clear both boxes.'
  else if (ViewerPw() <> '') and (Length(ViewerPw()) < {#MinPasswordLength}) then
    Result := 'The User password must have at least {#MinPasswordLength} characters. Or leave it empty.'
  else if (ViewerPw() <> '') and (ViewerPw() = AdminPw()) then
    Result := 'The User password must not be the same as the Admin password.';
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
    Result := 'Type the NAS user for the NAS password. Write it like NASNAME\user.';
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

function NextButtonClick(CurPageID: Integer): Boolean;
var
  Msg: String;
begin
  Result := True;
  Msg := '';
  if CurPageID = FirmPage.ID then Msg := CheckFirmPage()
  else if CurPageID = SourcePage.ID then Msg := SourceProblem(SourcePath())
  else if CurPageID = KeyPage.ID then Msg := KeyProblem(KeyFile())
  else if CurPageID = ProxyPage.ID then Msg := ProxyProblem(ProxyText())
  else if CurPageID = MailSrvPage.ID then Msg := CheckMailServerPage()
  else if CurPageID = MailPage.ID then Msg := CheckMailPage()
  else if CurPageID = RecipPage.ID then Msg := CheckRecipPage()
  else if CurPageID = DashPage.ID then Msg := CheckDashPage()
  else if CurPageID = PortPage.ID then Msg := CheckPortPage()
  else if CurPageID = NasPage.ID then Msg := CheckNasPage()
  else if CurPageID = WakePage.ID then Msg := CheckWakePage();
  if CurPageID = CheckPage.ID then
  begin
    if CheckFailCount > 0 then
      Msg := 'Setup cannot continue. Number of checks that failed: ' + IntToStr(CheckFailCount) + '. Read "What to do" ' +
        'under each FAIL. Fix the problem. Then press Check again.';
  end;
  if Msg <> '' then Result := Fail(Msg)
  else if not MailPortConfirmed(CurPageID) then Result := False
  else if not GmailPasswordConfirmed(CurPageID) then Result := False;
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
  if ChecksReportBlock() <> '' then Full := Full + 'Checks before install' + #13#10 + ChecksReportBlock() + #13#10;
  Full := Full + 'Install' + #13#10 + OutText + #13#10 + 'What to do next' + #13#10 + NextStepsBlock(Ran and (RC = 0));
  if (Kept <> '') and (not SaveStringToFile(Kept, Full, False)) then
    Log('WARNING: could not save the install report ' + Kept);
  ShowReport(Full);
end;

procedure CurPageChanged(CurPageID: Integer);
begin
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
