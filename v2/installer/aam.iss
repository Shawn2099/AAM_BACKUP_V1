; AAM Backup Inno Setup 6.x Installer (spec 30)
; Builds a single Windows x64 installer for Bin\aam.exe, Bin\rclone.exe, and THIRD_PARTY_LICENSES.txt.

#define MyAppName "AAM Backup"
#ifndef MyAppVersion
  #define MyAppVersion "2.0.0"
#endif
#define MyAppPublisher "AAM"
#define MyAppExeName "aam.exe"

[Setup]
AppId={{8D6E4A7B-4F7A-4A56-9E2E-1B3C5D7E9F01}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\AAM Backup
DisableDirPage=yes
DefaultGroupName={#MyAppName}
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputBaseFilename=aam-setup-{#MyAppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Files]
Source: "..\dist\aam.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\v2\third_party\rclone\v1.76.0\rclone.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\dist\THIRD_PARTY_LICENSES.txt"; DestDir: "{app}"; Flags: ignoreversion skipifsourcedoesntexist

[Icons]
Name: "{group}\Restore AAM Backup"; Filename: "{app}\{#MyAppExeName}"; Parameters: "restore"
Name: "{group}\Uninstall {#MyAppName}"; Filename: "{uninstallexe}"

[Run]
Filename: "{app}\{#MyAppExeName}"; Parameters: "install --quiet --report ""{tmp}\install-report.txt"""; Flags: runhidden waituntilterminated; Check: not IsUpgrade
Filename: "{app}\{#MyAppExeName}"; Parameters: "install --upgrade --quiet --new-bin ""{app}"" --report ""{tmp}\upgrade-report.txt"""; Flags: runhidden waituntilterminated; Check: IsUpgrade

[UninstallRun]
Filename: "{app}\{#MyAppExeName}"; Parameters: "uninstall --keep-data"; Flags: runhidden waituntilterminated; RunOnceId: "AamUninstall"

[Code]
function IsUpgrade(): Boolean;
begin
  Result := FileExists(ExpandConstant('{commonappdata}\AAM\config.toml'));
end;
