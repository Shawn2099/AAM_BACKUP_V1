; AAM Backup Inno Setup 6.x installer (spec 30, P110).
; One Windows x64 installer for aam.exe, rclone.exe and THIRD_PARTY_LICENSES.txt.
;
; First install: a short wizard collects the answers keys of RUNBOOK s6, writes them to an answers JSON file in
; a folder only Administrators and SYSTEM can open, runs `aam.exe install --answers <file> --quiet`, deletes the
; folder (aam.exe also zeroes and deletes the file on read), and shows the install report. The report (no
; secrets) is kept as %ProgramData%\AAM\install-report-<time>.txt.
; Upgrade (config.toml exists): no wizard pages. The new files go to a staging folder under {tmp}, and the
; NEW aam.exe in that staging folder runs `install --upgrade --new-bin <staging> --bin-dir {app}`: it stops the
; service, keeps the old binaries as *.prev, copies the new ones into {app}, starts the service and checks that it
; stays running (otherwise it puts the old ones back); the settings are kept.
; Silent first install: AAMBackupSetup-<ver>.exe /VERYSILENT /ANSWERS=<absolute path of an answers file>.
;
; Build with tools\build.ps1 -Installer (it passes MyAppVersion and DistDir).
;
; Every answers key below is written through JAddStr/JAddStrOpt/JAddArr/JAddBool with a literal key name;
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

[Icons]
Name: "{group}\Restore AAM Backup"; Filename: "{app}\{#MyAppExeName}"; Parameters: "restore"
Name: "{group}\Uninstall {#MyAppName}"; Filename: "{uninstallexe}"

[UninstallRun]
Filename: "{app}\{#MyAppExeName}"; Parameters: "uninstall --keep-data"; Flags: runhidden waituntilterminated; RunOnceId: "AamUninstall"

[Code]
var
  UpgradeMode: Boolean;     // config.toml existed when setup started
  AnswersParam: String;     // /ANSWERS=<file>: a ready answers file, no wizard pages
  AnswersDir: String;       // folder holding the answers file we wrote; deleted after use

  FirmPage: TInputQueryWizardPage;
  SourcePage: TInputDirWizardPage;
  ModePage: TInputOptionWizardPage;
  KeyPage: TInputFileWizardPage;
  MailPage: TInputQueryWizardPage;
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

// ---------------------------------------------------------------- wizard values

function FirmName(): String;      begin Result := Trim(FirmPage.Values[0]); end;
function CloudBucket(): String;   begin Result := Trim(FirmPage.Values[1]); end;
function CloudPrefix(): String;   begin Result := Trim(FirmPage.Values[2]); end;
function SourcePath(): String;    begin Result := Trim(SourcePage.Values[0]); end;
function KeyFile(): String;       begin Result := Trim(KeyPage.Values[0]); end;
function SmtpUser(): String;      begin Result := Trim(MailPage.Values[0]); end;
function SmtpPassword(): String;  begin Result := MailPage.Values[1]; end;
function Sender(): String;        begin Result := Trim(MailPage.Values[2]); end;
function Alerts(): String;        begin Result := RecipPage.Values[0]; end;
function Reports(): String;       begin Result := RecipPage.Values[1]; end;
function AdminPw(): String;       begin Result := DashPage.Values[0]; end;
function AdminPw2(): String;      begin Result := DashPage.Values[1]; end;
function ViewerPw(): String;      begin Result := DashPage.Values[2]; end;
function ViewerPw2(): String;     begin Result := DashPage.Values[3]; end;
function NasPath(): String;       begin Result := Trim(NasPage.Values[0]); end;
function NasUser(): String;       begin Result := Trim(NasPage.Values[1]); end;
function NasPassword(): String;   begin Result := NasPage.Values[2]; end;
function WakeMAC(): String;       begin Result := Trim(WakePage.Values[0]); end;
function WakeBroadcast(): String; begin Result := Trim(WakePage.Values[1]); end;

// BuildAnswersJson writes the answers object (RUNBOOK s6). Schedules and hours are left out on purpose: the
// program's defaults apply (P193) and can be changed later in the dashboard.
function BuildAnswersJson(): String;
var
  J: String;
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
  JAddStr(J, 'smtp_username', SmtpUser());
  JAddStr(J, 'smtp_password', SmtpPassword());
  JAddStrOpt(J, 'sender', Sender());
  JAddArr(J, 'alerts', Alerts());
  JAddArr(J, 'reports', Reports());
  JAddStr(J, 'admin_password', AdminPw());
  JAddStrOpt(J, 'viewer_password', ViewerPw());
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

function InitializeSetup(): Boolean;
begin
  Result := True;
  UpgradeMode := FileExists(ExpandConstant('{commonappdata}\AAM\config.toml'));
  AnswersParam := Trim(ExpandConstant('{param:ANSWERS|}'));
  AnswersDir := '';
  if UpgradeMode then
  begin
    if AnswersParam <> '' then
    begin
      // An upgrade keeps the settings; new answers on an installed machine go to aam.exe directly.
      SuppressibleMsgBox('AAM Backup is already installed, so setup upgrades it and keeps its settings; ' +
        'it does not take /ANSWERS. To apply an answers file, run as administrator:' + #13#10 +
        'aam.exe install --answers <file> --quiet' + #13#10 + #13#10 +
        'The answers file was not touched: ' + AnswersParam, mbCriticalError, MB_OK, IDOK);
      Result := False;
      Exit;
    end;
    Log('Existing install found: upgrade, settings are kept.');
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

procedure InitializeWizard();
begin
  FirmPage := CreateInputQueryPage(wpWelcome, 'Firm and cloud',
    'Firm name and the Google Cloud Storage bucket.',
    'The firm name appears in mail and on the dashboard. The bucket belongs to the client; the folder inside it may be left empty.');
  FirmPage.Add('Firm name:', False);
  FirmPage.Add('Cloud bucket name:', False);
  FirmPage.Add('Folder inside the bucket (optional):', False);

  SourcePage := CreateInputDirPage(FirmPage.ID, 'Source folder',
    'The folder or drive to back up.',
    'Choose the source folder or drive (for example E:\). It can be changed later on the dashboard.',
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

  MailPage := CreateInputQueryPage(KeyPage.ID, 'Mail account',
    'The account that sends alerts and reports.',
    'For Gmail use an app password. The sender address may be left empty (the account is used).');
  MailPage.Add('Mail account (user name):', False);
  MailPage.Add('App password:', True);
  MailPage.Add('Sender address (optional):', False);

  RecipPage := CreateInputQueryPage(MailPage.ID, 'Mail recipients',
    'Who gets the mail.',
    'Separate addresses with commas.');
  RecipPage.Add('Alerts go to:', False);
  RecipPage.Add('Reports go to (optional):', False);

  DashPage := CreateInputQueryPage(RecipPage.ID, 'Dashboard logins',
    'Passwords for the dashboard.',
    'The admin password is required, at least {#MinPasswordLength} characters. The viewer login is optional (read-only); leave it empty for none.');
  DashPage.Add('Admin password:', True);
  DashPage.Add('Admin password again:', True);
  DashPage.Add('Viewer password (optional):', True);
  DashPage.Add('Viewer password again:', True);

  NasPage := CreateInputQueryPage(DashPage.ID, 'NAS (optional)',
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

  WakePage := CreateInputQueryPage(NasPage.ID, 'NAS wake-up (optional)',
    'Wake the NAS before its backup (Wake-on-LAN).',
    'Leave both empty if the NAS is always on.');
  WakePage.Add('NAS network card MAC address (for example 00:11:22:33:44:55):', False);
  WakePage.Add('Broadcast address (for example 192.168.1.255):', False);

  ReportPage := CreateOutputMsgMemoPage(wpInstalling, 'Install report',
    'Result of the AAM Backup setup.',
    'The report is also saved in ' + ExpandConstant('{commonappdata}') + '\AAM.', '');
  ReportPage.RichEditViewer.Font.Name := 'Consolas';
end;

function IsWizardPage(PageID: Integer): Boolean;
begin
  Result := (PageID = FirmPage.ID) or (PageID = SourcePage.ID) or (PageID = ModePage.ID) or
    (PageID = KeyPage.ID) or (PageID = MailPage.ID) or (PageID = RecipPage.ID) or
    (PageID = DashPage.ID) or (PageID = NasPage.ID) or (PageID = WakePage.ID);
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := False;
  if IsWizardPage(PageID) and (UpgradeMode or (AnswersParam <> '')) then
    Result := True
  else if (PageID = WakePage.ID) and (NasPath() = '') then
    Result := True;
end;

function Fail(const Msg: String): Boolean;
begin
  MsgBox(Msg, mbError, MB_OK);
  Result := False;
end;

function NextButtonClick(CurPageID: Integer): Boolean;
begin
  Result := True;
  if CurPageID = FirmPage.ID then
  begin
    if FirmName() = '' then Result := Fail('Enter the firm name.')
    else if CloudBucket() = '' then Result := Fail('Enter the cloud bucket name.');
  end
  else if CurPageID = SourcePage.ID then
  begin
    if SourcePath() = '' then Result := Fail('Choose the source folder.')
    else if not DirExists(SourcePath()) then Result := Fail('The source folder does not exist: ' + SourcePath());
  end
  else if CurPageID = KeyPage.ID then
  begin
    if KeyFile() = '' then Result := Fail('Choose the cloud key file.')
    else if not FileExists(KeyFile()) then Result := Fail('The key file does not exist: ' + KeyFile());
  end
  else if CurPageID = MailPage.ID then
  begin
    if SmtpUser() = '' then Result := Fail('Enter the mail account.')
    else if Trim(SmtpPassword()) = '' then Result := Fail('Enter the app password of the mail account.');
  end
  else if CurPageID = RecipPage.ID then
  begin
    if ListCount(Alerts()) = 0 then Result := Fail('Enter at least one address for alerts.');
  end
  else if CurPageID = DashPage.ID then
  begin
    if Length(AdminPw()) < {#MinPasswordLength} then
      Result := Fail('The admin password must have at least {#MinPasswordLength} characters.')
    else if AdminPw() <> AdminPw2() then
      Result := Fail('The two admin passwords differ.')
    else if ViewerPw() <> ViewerPw2() then
      Result := Fail('The two viewer passwords differ.')
    else if (ViewerPw() <> '') and (Length(ViewerPw()) < {#MinPasswordLength}) then
      Result := Fail('The viewer password must have at least {#MinPasswordLength} characters.')
    else if (ViewerPw() <> '') and (ViewerPw() = AdminPw()) then
      Result := Fail('The viewer password must differ from the admin password.');
  end
  else if CurPageID = NasPage.ID then
  begin
    if NasPath() = '' then
    begin
      if (NasUser() <> '') or (NasPassword() <> '') or NasShutdownBox.Checked then
        Result := Fail('Enter the NAS path, or clear the NAS user, password and shutdown box.');
    end
    else if Copy(NasPath(), 1, 2) <> '\\' then
      Result := Fail('The NAS path must start with \\ (for example \\server\share\folder).')
    else if (NasPassword() <> '') and (NasUser() = '') then
      Result := Fail('Enter the NAS user for the NAS password.');
  end
  else if CurPageID = WakePage.ID then
  begin
    if (WakeMAC() = '') <> (WakeBroadcast() = '') then
      Result := Fail('Enter both the MAC address and the broadcast address, or neither.');
  end;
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
    Head := 'AAM Backup is set up.'
  else if UpgradeMode then
    Head := 'aam.exe install --upgrade ended with exit code ' + IntToStr(RC) + '. Read the report below. ' +
      'The previous program files are kept as aam.exe.prev and rclone.exe.prev in ' + ExpandConstant('{app}') + '.'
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
