; SaveHub for Windows: one installer for the SaveHub tray app, the SaveHub
; server and (optionally) the official Syncthing. Build with build.ps1.

#ifndef Version
  #define Version "0.0.0-dev"
#endif
#ifndef SyncthingVersion
  #define SyncthingVersion "unknown"
#endif
#define Out "out"

[Setup]
AppId={{6B1E3F2A-58C4-4D7B-9E21-5A3C0F9D2B71}
AppName=SaveHub
AppVersion={#Version}
AppVerName=SaveHub {#Version}
AppPublisher=SaveHub
AppPublisherURL=https://github.com/sjeongus/SaveHub
AppSupportURL=https://github.com/sjeongus/SaveHub/issues
DefaultDirName={localappdata}\SaveHub
DisableProgramGroupPage=yes
DisableDirPage=auto
; Per-user install: no administrator prompt.
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
WizardStyle=modern
SetupIconFile=savehub.ico
UninstallDisplayIcon={app}\SaveHub.exe
UninstallDisplayName=SaveHub
OutputDir={#Out}
OutputBaseFilename=SaveHub-Setup-{#Version}
Compression=lzma2/max
SolidCompression=yes
CloseApplications=force
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[CustomMessages]
english.StartAtSignIn=Start SaveHub when I sign in (recommended)
english.DesktopIcon=Create a desktop shortcut

[Tasks]
Name: "autostart"; Description: "{cm:StartAtSignIn}"
Name: "desktopicon"; Description: "{cm:DesktopIcon}"; Flags: unchecked

[Files]
Source: "{#Out}\bin\SaveHub.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#Out}\bin\savehub-server.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#Out}\bin\syncthing.exe"; DestDir: "{app}"; Flags: ignoreversion; Check: UseBundled
Source: "{#Out}\licenses\*"; DestDir: "{app}\licenses"; Flags: ignoreversion recursesubdirs
Source: "savehub.ico"; DestDir: "{app}"; Flags: ignoreversion
; Used by the setup pages before anything is installed.
Source: "{#Out}\bin\savehub-server.exe"; DestName: "savehub-check.exe"; Flags: dontcopy

[InstallDelete]
; Older versions put the shortcut in a "SaveHub" Start menu folder.
Type: filesandordirs; Name: "{autoprograms}\SaveHub"

[Icons]
Name: "{autoprograms}\SaveHub"; Filename: "{app}\SaveHub.exe"; IconFilename: "{app}\savehub.ico"; Comment: "Sync your game saves"
Name: "{autodesktop}\SaveHub"; Filename: "{app}\SaveHub.exe"; IconFilename: "{app}\savehub.ico"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "SaveHub"; ValueData: """{app}\SaveHub.exe"""; Flags: uninsdeletevalue; Tasks: autostart

[Run]
Filename: "{app}\SaveHub.exe"; Description: "Open SaveHub now"; Flags: postinstall nowait skipifsilent

[UninstallRun]
Filename: "{sys}\taskkill.exe"; Parameters: "/IM SaveHub.exe /F"; Flags: runhidden; RunOnceId: "StopSaveHub"

[UninstallDelete]
Type: filesandordirs; Name: "{app}\licenses"

[Code]
var
  ModePage: TInputOptionWizardPage;
  FoldersPage: TInputDirWizardPage;
  ConnectPage: TInputQueryWizardPage;
  Upgrade: Boolean;
  FoundURL, FoundKey, CheckedServerPath: String;
  FoldersEdited: Boolean;

function SettingsFile(): String;
begin
  Result := ExpandConstant('{localappdata}\SaveHub\settings.ini');
end;

function UseBundled(): Boolean;
begin
  if Upgrade then
    Result := GetIniString('SaveHub', 'mode', 'bundled', SettingsFile()) <> 'external'
  else
    Result := ModePage.SelectedValueIndex = 0;
end;

// Reads "key=value" lines printed by savehub-check.exe.
function OutputValue(const Lines: TArrayOfString; const Key: String): String;
var
  I: Integer;
begin
  Result := '';
  for I := 0 to GetArrayLength(Lines) - 1 do
    if Pos(Key + '=', Lines[I]) = 1 then
    begin
      Result := Copy(Lines[I], Length(Key) + 2, MaxInt);
      Exit;
    end;
end;

function RunCheck(const Params: String; var Lines: TArrayOfString): Integer;
var
  Output: TExecOutput;
  ResultCode: Integer;
begin
  ExtractTemporaryFile('savehub-check.exe');
  if not ExecAndCaptureOutput(ExpandConstant('{tmp}\savehub-check.exe'), Params, '', SW_HIDE, ewWaitUntilTerminated, ResultCode, Output) then
    ResultCode := -1;
  Lines := Output.StdOut;
  Result := ResultCode;
end;

procedure FindSyncthing();
var
  Lines: TArrayOfString;
begin
  if RunCheck('find-syncthing', Lines) = 0 then
    if OutputValue(Lines, 'found') = 'true' then
    begin
      FoundURL := OutputValue(Lines, 'url');
      FoundKey := OutputValue(Lines, 'api_key');
    end;
end;

procedure InitializeWizard();
begin
  Upgrade := FileExists(SettingsFile());
#ifdef ForceFresh
  Upgrade := False;
#endif

  ModePage := CreateInputOptionPage(wpSelectDir,
    'How should SaveHub sync?',
    'SaveHub uses Syncthing to move saves between your devices.',
    'Choose how SaveHub gets to Syncthing. If you''re not sure, keep the first option.',
    True, False);
  ModePage.Add('Set up Syncthing for me (recommended)' + #13#10 +
    'SaveHub installs and runs its own copy of Syncthing in the background. There''s nothing else to set up.');
  ModePage.Add('Use a Syncthing I already have' + #13#10 +
    'Connect to Syncthing running on this PC, or on another computer such as a NAS.');

  FoldersPage := CreateInputDirPage(ModePage.ID,
    'Where should SaveHub keep your saves?',
    'The defaults work well for most people.',
    'SaveHub keeps every version of every save in its library, and puts each device''s synced save folders next to it. Click Next to use these folders, or Browse to pick others. Uninstalling SaveHub never deletes them.',
    False, '');
  FoldersPage.Add('Save library (history of every save):');
  FoldersPage.Add('Synced device folders:');

  ConnectPage := CreateInputQueryPage(FoldersPage.ID,
    'Connect to your Syncthing',
    'SaveHub needs your Syncthing''s address and API key to manage it.',
    'In Syncthing''s web page, open Actions > Settings > General and copy the API Key. If Syncthing runs on another computer, the synced device folders you chose must be a shared folder that Syncthing also uses; enter where that folder is on the Syncthing computer.');
  ConnectPage.Add('Syncthing address (for example http://192.168.1.50:8384):', False);
  ConnectPage.Add('API key:', True);
  ConnectPage.Add('That folder on the Syncthing computer (leave empty if Syncthing runs on this PC):', False);

  FindSyncthing();
  if FoundKey <> '' then
  begin
    ModePage.SelectedValueIndex := 1;
    ModePage.SubCaptionLabel.Caption := 'SaveHub found Syncthing on this PC and picked it for you.';
    ConnectPage.Values[0] := FoundURL;
    ConnectPage.Values[1] := FoundKey;
  end
  else
  begin
    ModePage.SelectedValueIndex := 0;
    ConnectPage.Values[0] := 'http://';
  end;
end;

procedure CurPageChanged(CurPageID: Integer);
begin
  // Default the save folders into the install folder, following any change to it.
  if (CurPageID = FoldersPage.ID) and not FoldersEdited then
  begin
    FoldersPage.Values[0] := AddBackslash(WizardDirValue) + 'Library';
    FoldersPage.Values[1] := AddBackslash(WizardDirValue) + 'Devices';
  end;
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := False;
  // Updating an existing install keeps its settings.
  if Upgrade and ((PageID = ModePage.ID) or (PageID = FoldersPage.ID) or (PageID = ConnectPage.ID)) then
    Result := True
  else if PageID = ConnectPage.ID then
    Result := ModePage.SelectedValueIndex = 0;
end;

function NextButtonClick(CurPageID: Integer): Boolean;
var
  Lines: TArrayOfString;
  Params, Msg: String;
begin
  Result := True;
  if CurPageID = FoldersPage.ID then
  begin
    FoldersEdited := (FoldersPage.Values[0] <> AddBackslash(WizardDirValue) + 'Library') or (FoldersPage.Values[1] <> AddBackslash(WizardDirValue) + 'Devices');
    if CompareText(FoldersPage.Values[0], FoldersPage.Values[1]) = 0 then
    begin
      MsgBox('Choose two different folders: one for the save library and one for the synced device folders.', mbError, MB_OK);
      Result := False;
    end;
  end
  else if CurPageID = ConnectPage.ID then
  begin
    WizardForm.NextButton.Enabled := False;
    try
      Params := 'check-syncthing --url "' + Trim(ConnectPage.Values[0]) + '" --api-key "' + Trim(ConnectPage.Values[1]) +
        '" --devices "' + FoldersPage.Values[1] + '" --server-path "' + Trim(ConnectPage.Values[2]) + '"';
      if RunCheck(Params, Lines) = 0 then
      begin
        CheckedServerPath := OutputValue(Lines, 'syncthing_path');
        Msg := OutputValue(Lines, 'message');
        MsgBox(Msg, mbInformation, MB_OK);
      end
      else
      begin
        Msg := OutputValue(Lines, 'message');
        if Msg = '' then
          Msg := 'SaveHub couldn''t check this Syncthing.';
        MsgBox(Msg, mbError, MB_OK);
        Result := False;
      end;
    finally
      WizardForm.NextButton.Enabled := True;
    end;
  end;
end;

function UpdateReadyMemo(Space, NewLine, MemoUserInfoInfo, MemoDirInfo, MemoTypeInfo, MemoComponentsInfo, MemoGroupInfo, MemoTasksInfo: String): String;
var
  S: String;
begin
  S := '';
  if MemoDirInfo <> '' then
    S := MemoDirInfo + NewLine + NewLine;
  if not Upgrade then
  begin
    S := S + 'Syncthing:' + NewLine;
    if ModePage.SelectedValueIndex = 0 then
      S := S + Space + 'SaveHub sets up its own copy' + NewLine
    else
      S := S + Space + 'Your Syncthing at ' + Trim(ConnectPage.Values[0]) + NewLine;
    S := S + NewLine + 'Save library:' + NewLine + Space + FoldersPage.Values[0] + NewLine;
    S := S + NewLine + 'Synced device folders:' + NewLine + Space + FoldersPage.Values[1] + NewLine + NewLine;
  end
  else
    S := S + 'Your settings and saves are kept as they are.' + NewLine + NewLine;
  Result := S + MemoTasksInfo;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  // Stop a running SaveHub (its Syncthing and server stop with it).
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/IM SaveHub.exe /F', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Sleep(1000);
  Result := '';
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  F: String;
begin
  if (CurStep = ssPostInstall) and not Upgrade then
  begin
    F := SettingsFile();
    ForceDirectories(ExtractFileDir(F));
    SetIniString('SaveHub', 'library_dir', FoldersPage.Values[0], F);
    SetIniString('SaveHub', 'devices_dir', FoldersPage.Values[1], F);
    if ModePage.SelectedValueIndex = 0 then
      SetIniString('SaveHub', 'mode', 'bundled', F)
    else
    begin
      SetIniString('SaveHub', 'mode', 'external', F);
      SetIniString('SaveHub', 'syncthing_url', Trim(ConnectPage.Values[0]), F);
      SetIniString('SaveHub', 'syncthing_api_key', Trim(ConnectPage.Values[1]), F);
      SetIniString('SaveHub', 'syncthing_path', CheckedServerPath, F);
    end;
  end;
end;

function InsideApp(const Dir: String): Boolean;
begin
  Result := Pos(Lowercase(AddBackslash(ExpandConstant('{app}'))), Lowercase(AddBackslash(Dir))) = 1;
end;

var
  DeleteData: Boolean;
  KeptDirs: String;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Lib, Dev: String;
begin
  if (CurUninstallStep = usUninstall) and not UninstallSilent then
  begin
    Lib := GetIniString('SaveHub', 'library_dir', '', SettingsFile());
    Dev := GetIniString('SaveHub', 'devices_dir', '', SettingsFile());
    DeleteData := MsgBox('Also delete your SaveHub data?' + #13#10#13#10 +
      'This removes the save library (every saved version), the synced device folders, SaveHub''s settings and its Syncthing setup. ' +
      'Choose No to keep them, so reinstalling SaveHub picks up where you left off.', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
    KeptDirs := '';
    if (Lib <> '') and not InsideApp(Lib) then KeptDirs := KeptDirs + #13#10 + Lib;
    if (Dev <> '') and not InsideApp(Dev) then KeptDirs := KeptDirs + #13#10 + Dev;
  end;
  if (CurUninstallStep = usPostUninstall) and DeleteData then
  begin
    DelTree(ExpandConstant('{app}'), True, True, True);
    DelTree(ExpandConstant('{localappdata}\SaveHub'), True, True, True);
    if KeptDirs <> '' then
      MsgBox('These folders are outside SaveHub''s folder, so they were kept. Delete them yourself if you don''t need them:' + #13#10 + KeptDirs, mbInformation, MB_OK);
  end;
end;
