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
#define MyAppPublisher "AAM"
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
; Z2: the two `dontcopy` lines that give the check page aam.exe and rclone.exe before anything is installed
; (ExtractTemporaryFile) go here.

[Icons]
Name: "{group}\Restore AAM Backup"; Filename: "{app}\{#MyAppExeName}"; Parameters: "restore"
Name: "{group}\Uninstall {#MyAppName}"; Filename: "{uninstallexe}"

[UninstallRun]
Filename: "{app}\{#MyAppExeName}"; Parameters: "uninstall --keep-data"; Flags: runhidden waituntilterminated; RunOnceId: "AamUninstall"

[Code]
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
    Result := 'The bucket name "' + B + '" is not valid. A bucket name has 3 to 63 characters: small letters, digits, ' +
      'dashes, dots and underscores, no spaces and no capital letters, starting and ending with a letter or digit. ' +
      'Copy the name from the Google Cloud console.';
end;

function PrefixProblem(const P: String): String;
begin
  Result := '';
  if P = '' then Exit;
  if (Length(P) > 200) or HasControlChar(P) or (Pos('\', P) > 0) or (Copy(P, 1, 1) = '/') or
     (Copy(P, Length(P), 1) = '/') or (Pos('/../', '/' + P + '/') > 0) or (Pos('//', P) > 0) then
    Result := 'The folder inside the bucket "' + P + '" is not valid. Write it like backups/client1: forward slashes ' +
      'only, none at the start or the end, no "..", at most 200 characters. Leave it empty for the bucket root.';
end;

function SourceProblem(const P: String): String;
var
  C: Integer;
begin
  Result := '';
  if P = '' then
  begin
    Result := 'Choose the source folder: press Browse and pick the folder or drive that holds the data.';
    Exit;
  end;
  C := 0;
  if Length(P) >= 1 then C := Ord(P[1]);
  if (Copy(P, 1, 2) = '\\') or (Pos('/', P) > 0) or (Pos('\..\', P + '\') > 0) or HasControlChar(P) or
     (Length(P) < 3) or (Copy(P, 2, 2) <> ':\') or not (IsLowerC(C) or IsUpperC(C)) then
  begin
    Result := 'The source must be a folder or drive on this server, written like E:\ or E:\Data. A network path ' +
      '(\\server\share) cannot be the source. Press Browse and choose the folder.';
    Exit;
  end;
  if not DirExists(P) then
    Result := 'The folder ' + P + ' does not exist, or it is a file and not a folder. Press Browse and choose an existing folder.';
end;

function KeyProblem(const F: String): String;
var
  Data: AnsiString;
  Size: Integer;
begin
  Result := '';
  if F = '' then
  begin
    Result := 'Choose the Google Cloud key file: press Browse and pick the .json file downloaded from the Google Cloud console.';
    Exit;
  end;
  if not FileExists(F) then
  begin
    Result := 'The key file ' + F + ' does not exist. Press Browse and choose the .json file you downloaded from the Google Cloud console.';
    Exit;
  end;
  if FileSize(F, Size) and (Size > 262144) then
  begin
    Result := 'This file is too big to be a Google Cloud key file. Choose the small .json file downloaded for the service account.';
    Exit;
  end;
  if not LoadStringFromFile(F, Data) then
  begin
    Result := 'The key file cannot be read. Close it in any other program, check that you may open it, and try again.';
    Exit;
  end;
  if (Pos('"client_email"', String(Data)) = 0) or (Pos('"private_key"', String(Data)) = 0) then
    Result := 'This is not a Google service account key file (JSON). Download the key again from the Google Cloud ' +
      'console: IAM, Service accounts, Keys, Add key, JSON.';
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
    Result := 'The proxy must be written http://host:port, for example http://proxy.office.local:3128, with a port ' +
      'from 1 to 65535, and no user name, password or path. Leave it empty if this server reaches the internet directly.';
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
      Result := 'The NAS path has an empty part. Write it like \\nas\share\backup, with one backslash between the parts and none at the end.';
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
    Result := 'The MAC address must be six pairs of letters or digits 0 to 9 and A to F, like 00:11:22:33:44:55. ' +
      'It is printed on the NAS or shown in its network settings. It cannot be all zeros or all F.';
end;

function BroadcastProblem(const B: String): String;
begin
  Result := '';
  if B = '' then Exit;
  if not IsIPv4(B) then
    Result := 'The broadcast address must be four numbers from 0 to 255 with dots, like 192.168.1.255 (the last ' +
      'address of the network the NAS is on).';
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
      SuppressibleMsgBox('AAM Backup settings already exist on this machine, so setup keeps them; ' +
        'it does not take /ANSWERS. To apply an answers file, run as administrator:' + #13#10 +
        'aam.exe install --answers <file> --quiet' + #13#10 + #13#10 +
        'The answers file was not touched: ' + AnswersParam, mbCriticalError, MB_OK, IDOK);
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
      SuppressibleMsgBox('The answers file given with /ANSWERS was not found:' + #13#10 + AnswersParam,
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
  MailSrvPage := CreateCustomPage(AfterID, 'Mail server',
    'Which mail server sends the alerts and reports?');

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.Caption := 'Mail service:';
  L.Top := 0;
  ProviderBox := TNewComboBox.Create(MailSrvPage);
  ProviderBox.Parent := MailSrvPage.Surface;
  ProviderBox.Style := csDropDownList;
  ProviderBox.Top := L.Top + L.Height + ScaleY(4);
  ProviderBox.Width := MailSrvPage.SurfaceWidth;
  ProviderBox.Items.Add('Gmail (smtp.gmail.com)');
  ProviderBox.Items.Add('Microsoft 365 (smtp.office365.com)');
  ProviderBox.Items.Add('Other mail server');
  ProviderBox.OnChange := @ProviderChanged;

  L := TNewStaticText.Create(MailSrvPage);
  L.Parent := MailSrvPage.Surface;
  L.Caption := 'Mail server name:';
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
  L.Caption := 'Gmail and Microsoft 365 fill in the name and port for you. Choose "Other mail server" for any ' +
    'other SMTP server, then type its name and pick 587 or 465 (or type another port).';

  ProviderBox.ItemIndex := 0;
  ProviderChanged(nil);
end;

procedure InitializeWizard();
begin
  FirmPage := CreateInputQueryPage(wpWelcome, 'Firm and cloud',
    'Firm name and the Google Cloud Storage bucket.',
    'The firm name appears in mail and on the dashboard. The bucket belongs to the client; the folder inside it may be left empty.');
  FirmPage.Add('Firm name:', False);
  FirmPage.Add('Cloud bucket name (small letters, digits, dashes):', False);
  FirmPage.Add('Folder inside the bucket (optional, like backups/client1):', False);

  // Mode 3 (reinstall on kept data): the only page. Created after FirmPage so it sits right after the welcome page (Inno puts a page
  // directly after the one it names), and before the check page Z2 adds at the end of the chain.
  KeptPage := CreateOutputMsgPage(wpWelcome, 'Earlier settings found',
    'AAM Backup was installed here before, and its data was kept.',
    'The settings and history of the earlier install were found and are kept.' + #13#10 + #13#10 +
    'Setup installs the program files again and starts AAM Backup with those settings. Nothing is asked and ' +
    'nothing is changed. To change a setting afterwards, use Settings on the dashboard.');

  SourcePage := CreateInputDirPage(FirmPage.ID, 'Source folder',
    'The folder or drive to back up.',
    'Choose the source folder or drive (for example E:\). It must exist on this server. It can be changed later on the dashboard.',
    False, '');
  SourcePage.Add('');

  ModePage := CreateInputOptionPage(SourcePage.ID, 'Source layout',
    'What should be backed up from the source?', '', True, False);
  ModePage.Add('Year folders only (FY 26-27, FY 27-28, ...)');
  ModePage.Add('The whole folder or drive');
  ModePage.Values[0] := True;

  KeyPage := CreateInputFilePage(ModePage.ID, 'Cloud key',
    'The Google Cloud service-account key file.',
    'Select the key file (JSON). The installer reads it and stores the key encrypted; the file itself is left where it is.');
  KeyPage.Add('Key file:', 'Key files (*.json)|*.json|All files|*.*', '.json');
  // Z2: the "Test cloud" button and its result line go on KeyPage.Surface, below the key file edit.

  ProxyPage := CreateInputQueryPage(KeyPage.ID, 'Internet',
    'Does this server reach the internet through a proxy? (optional)',
    'Most servers do not need this: leave it empty. If your office uses a proxy server, write it as http://host:port, for example http://proxy.office.local:3128.');
  ProxyPage.Add('Proxy (optional):', False);

  CreateMailServerPage(ProxyPage.ID);

  MailPage := CreateInputQueryPage(MailSrvPage.ID, 'Mail account',
    'The account that sends alerts and reports.',
    'For Gmail use an app password (16 letters), not the account password. The sender address may be left empty (the account is used).');
  MailPage.Add('Mail account (user name):', False);
  MailPage.Add('App password:', True);
  MailPage.Add('Sender address (optional):', False);

  RecipPage := CreateInputQueryPage(MailPage.ID, 'Mail recipients',
    'Who gets the mail.',
    'Separate addresses with commas.');
  RecipPage.Add('Alerts go to:', False);
  RecipPage.Add('Reports go to (optional):', False);
  // Z2: the "Send trial mail" button and its result line go on RecipPage.Surface, below the two edits.

  DashPage := CreateInputQueryPage(RecipPage.ID, 'Dashboard logins',
    'Passwords for the dashboard.',
    'The admin password is required, at least {#MinPasswordLength} characters. The viewer login is optional (read-only); leave it empty for none.');
  DashPage.Add('Admin password:', True);
  DashPage.Add('Admin password again:', True);
  DashPage.Add('Viewer password (optional):', True);
  DashPage.Add('Viewer password again:', True);

  // The port has its own short page: five edits do not fit on one page.
  PortPage := CreateInputQueryPage(DashPage.ID, 'Dashboard port',
    'The port the dashboard listens on.',
    'Keep 8443 unless another program on this server already uses it. Use a number from 1024 to 65535.');
  PortPage.Add('Dashboard port:', False);
  PortPage.Values[0] := '8443';

  NasPage := CreateInputQueryPage(PortPage.ID, 'NAS (optional)',
    'A second copy on a network share.',
    'Leave the path empty for no NAS. Path form: \\server\share\folder');
  NasPage.Add('NAS path:', False);
  NasPage.Add('NAS user (for example server\aambackup):', False);
  NasPage.Add('NAS password:', True);
  NasShutdownBox := TNewCheckBox.Create(NasPage);
  NasShutdownBox.Parent := NasPage.Surface;
  NasShutdownBox.Top := NasPage.Edits[2].Top + NasPage.Edits[2].Height + ScaleY(12);
  NasShutdownBox.Width := NasPage.SurfaceWidth;
  NasShutdownBox.Caption := 'Shut the NAS down after its backup';
  NasShutdownBox.Checked := False;
  // Z2: the "Test NAS" button and its result line go on NasPage.Surface, below NasShutdownBox.

  WakePage := CreateInputQueryPage(NasPage.ID, 'NAS wake-up (optional)',
    'Wake the NAS before its backup (Wake-on-LAN).',
    'Leave both empty if the NAS is always on.');
  WakePage.Add('NAS network card MAC address (for example 00:11:22:33:44:55):', False);
  WakePage.Add('Broadcast address (for example 192.168.1.255):', False);
  // Z2: the "Test wake-up" and "Test shutdown" buttons (with their tick box) go on WakePage.Surface.

  // Z2: the pre-install check page is created here: CheckPage := CreateCustomPage(WakePage.ID, ...). It is the
  // last page before the files are copied. Add it to IsWizardPage (first-install pages) and, in upgrade and
  // reinstall-on-kept-data modes, show it with the preinstall group only (ShouldSkipPage lets it through).

  ReportPage := CreateOutputMsgMemoPage(wpInstalling, 'Install report',
    'Result of the AAM Backup setup.',
    'The report is also saved in ' + ExpandConstant('{commonappdata}') + '\AAM.', '');
  ReportPage.RichEditViewer.Font.Name := 'Consolas';
end;

function IsWizardPage(PageID: Integer): Boolean;
begin
  Result := (PageID = FirmPage.ID) or (PageID = SourcePage.ID) or (PageID = ModePage.ID) or
    (PageID = KeyPage.ID) or (PageID = ProxyPage.ID) or (PageID = MailSrvPage.ID) or (PageID = MailPage.ID) or
    (PageID = RecipPage.ID) or (PageID = DashPage.ID) or (PageID = PortPage.ID) or (PageID = NasPage.ID) or (PageID = WakePage.ID);
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := False;
  if PageID = KeptPage.ID then
    Result := not KeptMode
  else if (PageID = wpSelectDir) and KeptMode then
    Result := True  // B2: one page only; the files go to the default folder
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
    Result := 'Enter the firm name. It appears in the mail and on the dashboard.'
  else if Length(FirmName()) > 80 then
    Result := 'The firm name is too long. Use at most 80 characters.'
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
    Result := 'Type the name of the mail server, for example smtp.example.com. Your mail provider or IT contact has it.'
  else if not ValidHostName(SmtpHost()) then
    Result := 'The mail server name "' + SmtpHost() + '" is not valid. Use only letters, digits, dots and dashes, ' +
      'like smtp.example.com, with no spaces and no http://.'
  else
  begin
    Port := ParsePortText(SmtpPortText());
    if Port < 0 then
      Result := 'The mail port must be a number from 1 to 65535. Use 587 (STARTTLS) or 465 (TLS).';
  end;
end;

function CheckMailPage(): String;
begin
  Result := '';
  if SmtpUser() = '' then
    Result := 'Enter the mail account that sends the mail (for Gmail, the full address).'
  else if IsGmailHost() and (not ValidEmail(SmtpUser())) then
    Result := 'For Gmail the account is the full address, like name@gmail.com.'
  else if Trim(SmtpPassword()) = '' then
    Result := 'Enter the app password of the mail account. For Gmail make one in the Google account: Security, App passwords.'
  else if (Sender() <> '') and (not ValidEmail(Sender())) then
    Result := 'The sender address "' + Sender() + '" is not an address. Write it like name@example.com, or leave it empty to use the account.'
  else if IsGmailHost() and (Sender() <> '') and (CompareText(Sender(), SmtpUser()) <> 0) then
    Result := 'Gmail sends only as the account itself. Make the sender address the same as the account (' + SmtpUser() +
      '), or leave it empty.'
  else if (Sender() = '') and (not ValidEmail(SmtpUser())) then
    Result := 'The mail account "' + SmtpUser() + '" is not an address, so mail needs a sender address. Enter the ' +
      'sender address, like alerts@example.com.';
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
    Result := MsgBox('A Gmail app password has 16 letters (shown in four groups of four). What you typed has ' +
      IntToStr(Length(Plain)) + '. Gmail refuses the normal account password.' + #13#10 + #13#10 +
      'Use it anyway?', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
end;

function CheckRecipPage(): String;
var
  Bad: String;
begin
  Result := '';
  if ListCount(Alerts()) = 0 then
    Result := 'Enter at least one address for alerts, like name@example.com. Separate several with commas.'
  else
  begin
    Bad := FirstBadAddress(Alerts());
    if Bad <> '' then
      Result := '"' + Bad + '" in the alert list is not an address. Write addresses like name@example.com, separated by commas.'
    else
    begin
      Bad := FirstBadAddress(Reports());
      if Bad <> '' then
        Result := '"' + Bad + '" in the report list is not an address. Write addresses like name@example.com, separated by commas, or leave the list empty.';
    end;
  end;
end;

function CheckDashPage(): String;
begin
  Result := '';
  if Length(AdminPw()) < {#MinPasswordLength} then
    Result := 'The admin password must have at least {#MinPasswordLength} characters. Use a longer one.'
  else if AdminPw() <> AdminPw2() then
    Result := 'The two admin passwords differ. Type the same password in both boxes.'
  else if ViewerPw() <> ViewerPw2() then
    Result := 'The two viewer passwords differ. Type the same password in both boxes, or clear both.'
  else if (ViewerPw() <> '') and (Length(ViewerPw()) < {#MinPasswordLength}) then
    Result := 'The viewer password must have at least {#MinPasswordLength} characters, or be left empty.'
  else if (ViewerPw() <> '') and (ViewerPw() = AdminPw()) then
    Result := 'The viewer password must differ from the admin password.';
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
      Result := 'Enter the NAS path, or clear the NAS user, password and shutdown box.';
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
    Result := 'This path is on this server. The backup must go to another machine; enter the path of the NAS.'
  else if (not ModePage.Values[0]) and (Slashes < 2) then
    Result := 'Because the whole drive or folder is backed up, the NAS path must include a folder below the share, like \\nas\share\backup.'
  else if (NasUser() <> '') and (NasUserProblem(NasUser())) then
    Result := 'The NAS user must be written user or NASNAME\user, with at most 104 characters and none of / : * ? " < > | @. Try the form NASNAME\user.'
  else if (NasUser() <> '') and (NasPassword() = '') then
    Result := 'Enter the NAS password for the NAS user, or clear the user to use the Windows login.'
  else if (NasUser() = '') and (NasPassword() <> '') then
    Result := 'Enter the NAS user for the NAS password, written like NASNAME\user.';
end;

function CheckWakePage(): String;
begin
  Result := '';
  if (WakeMAC() = '') <> (WakeBroadcast() = '') then
    Result := 'Enter both the MAC address and the broadcast address, or neither.'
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
      Result := MsgBox('Port ' + IntToStr(SmtpPortValue()) + ' is not a usual mail port. Mail servers normally use ' +
        '587 (STARTTLS) or 465 (TLS).' + #13#10 + #13#10 + 'Use port ' + IntToStr(SmtpPortValue()) + ' anyway?',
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
  // Z2: the check page's Next (blocked while a FAIL row exists) is handled here, before the files are copied.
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
    Err := 'could not create ' + AnswersDir;
    Exit;
  end;
  if not Exec(ExpandConstant('{sys}\icacls.exe'),
      '"' + AnswersDir + '" /inheritance:r /grant:r *S-1-5-32-544:(OI)(CI)F *S-1-5-18:(OI)(CI)F',
      '', SW_HIDE, ewWaitUntilTerminated, RC) or (RC <> 0) then
  begin
    Err := 'could not restrict access to ' + AnswersDir + ' (icacls exit ' + IntToStr(RC) + ')';
    Exit;
  end;
  FileName := AnswersDir + '\answers.json';
  if not SaveStringToFile(FileName, BuildAnswersJson(), False) then
  begin
    Err := 'could not write ' + FileName;
    Exit;
  end;
  Result := True;
end;

// ---------------------------------------------------------------- run aam.exe install

// Z2: the final report is assembled in RunAamInstall below: Head + Output. Z2 puts the "Checks before install"
// block in front of it and the "What to do next" block after it (plan 4.6), and writes the same text to the saved
// install-report file (Kept is a copy of aam.exe's own report today).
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
      ShowReport('The settings could not be handed to AAM Backup: ' + Err + #13#10 + #13#10 +
        'The program files are installed. Run "aam.exe install --answers <file>" as administrator (RUNBOOK section 6).');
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

  Kept := '';
  if FileExists(TmpReport) and ForceDirectories(ExpandConstant('{commonappdata}\AAM')) then
  begin
    if UpgradeMode then
      Kept := ExpandConstant('{commonappdata}\AAM\upgrade-report-') + GetDateTimeString('yyyymmdd-hhnnss', #0, #0) + '.txt'
    else
      Kept := ExpandConstant('{commonappdata}\AAM\install-report-') + GetDateTimeString('yyyymmdd-hhnnss', #0, #0) + '.txt';
    if not FileCopy(TmpReport, Kept, False) then Kept := '';
  end;

  Output := '';
  if not LoadStringFromFile(TmpOut, Output) then
    if not LoadStringFromFile(TmpReport, Output) then Output := '';

  if not Ran then
  begin
    Head := 'aam.exe could not be started: ' + SysErrorMessage(RC);
    RC := -1;
  end
  else if RC = 0 then
  begin
    Head := 'AAM Backup is set up.';
    if KeptMode then Head := Head + ' The earlier settings and history were kept.';
  end
  else if UpgradeMode then
  begin
    // S1: after an automatic rollback the old files are back in place, so the .prev copies are not the story.
    Head := 'aam.exe install --upgrade ended with exit code ' + IntToStr(RC) + '. Read the report below. ';
    if Pos('The previous version was put back and is running', String(Output)) > 0 then
      Head := Head + 'The new version did not stay running, so the previous version was put back; it is running. ' +
        'Fix the cause named in the report and run this setup again.'
    else if Pos('Nothing was swapped', String(Output)) > 0 then
      Head := Head + 'The program files were not changed and the service was started again. ' +
        'Fix the cause named in the report and run this setup again.'
    else
      Head := Head + 'If the upgrade stopped part way, the previous program files are kept as aam.exe.prev and ' +
        'rclone.exe.prev in ' + ExpandConstant('{app}') + '.';
  end
  else if KeptMode then
    Head := 'aam.exe install ended with exit code ' + IntToStr(RC) + '. The program files are installed and the ' +
      'earlier settings and history are kept. Read the report below, fix the cause, and run this setup again.'
  else if FileExists(ExpandConstant('{commonappdata}\AAM\config.toml')) then
    Head := 'aam.exe install ended with exit code ' + IntToStr(RC) + '. AAM Backup is installed with these settings. ' +
      'Read the report below; fix the cause on the dashboard, or run "aam.exe install --answers <file>" as administrator.'
  else
    Head := 'aam.exe install ended with exit code ' + IntToStr(RC) + '. The program files are installed but not set up. ' +
      'Read the report below, correct the cause and run this setup again.';
  if Kept <> '' then Head := Head + #13#10 + 'Report saved: ' + Kept;
  Log(Head);
  Log('aam.exe install exit code: ' + IntToStr(RC));
  ShowReport(Head + #13#10 + #13#10 + Output);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then RunAamInstall();
end;

procedure DeinitializeSetup();
begin
  DeleteAnswersDir();
end;
