#ifndef AppVersion
  #define AppVersion "1.0.0"
#endif
#ifndef StageDir
  #define StageDir "..\stage\windows-amd64"
#endif
#ifndef OutDir
  #define OutDir "..\out"
#endif

[Setup]
AppId={{6E2B6C1D-8C55-4C1E-9B0B-2F1A7D3C9E41}
AppName=TubbyFish Link
AppVersion={#AppVersion}
AppVerName=TubbyFish Link {#AppVersion}
AppPublisher=TubbyFish
AppPublisherURL=https://tubbyfish.com
DefaultDirName={localappdata}\TubbyFish\Link
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir={#OutDir}
OutputBaseFilename=TubbyFish-Link-Setup-{#AppVersion}-x64
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
UninstallDisplayName=TubbyFish Link
UninstallDisplayIcon={app}\tubbyfish-link.exe
CloseApplications=no
RestartApplications=no

[Files]
Source: "{#StageDir}\*"; DestDir: "{app}"; Flags: recursesubdirs createallsubdirs ignoreversion

[Icons]
Name: "{userprograms}\TubbyFish Link"; Filename: "{app}\tubbyfish-link.exe"; Parameters: "run"

[Run]
Filename: "{app}\tubbyfish-link.exe"; Parameters: "autostart on"; Flags: runhidden waituntilterminated
Filename: "{app}\tubbyfish-link.exe"; Parameters: "run"; Description: "Start TubbyFish Link"; Flags: nowait postinstall runasoriginaluser skipifsilent

[UninstallRun]
Filename: "{app}\tubbyfish-link.exe"; Parameters: "uninstall --from-installer {code:PurgeFlag}"; Flags: runhidden waituntilterminated; RunOnceId: "LinkUninstall"

[Code]
var
  Purge: Boolean;

function InitializeUninstall(): Boolean;
begin
  Purge := False;
  if not UninstallSilent() then
    Purge := MsgBox('Also delete TubbyFish Link''s local data on this computer (sign-in, keys, logs)?',
      mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  Result := True;
end;

function PurgeFlag(Param: String): String;
begin
  if Purge then
    Result := '--purge'
  else
    Result := '';
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code: Integer;
  Exe: String;
begin
  Exe := ExpandConstant('{app}\tubbyfish-link.exe');
  if FileExists(Exe) then
  begin
    Exec(Exe, 'quit', '', SW_HIDE, ewWaitUntilTerminated, Code);
    Sleep(3000);
  end;
  Result := '';
end;
