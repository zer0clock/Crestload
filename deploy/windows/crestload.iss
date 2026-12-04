; Crestload - Windows 安装包定义（Inno Setup 6）
;
; 构建：scripts\build-installer.ps1 [-Version x.y.z]
; 产物：dist\Crestload-Setup-<version>.exe（用户级安装，无需管理员）

#ifndef MyAppVersion
  #define MyAppVersion "dev"
#endif

#define MyAppName "Crestload"
#define MyAppExeName "crestload.exe"
#define MyAppURL "https://github.com/zer0clock/Crestload"
#define MyAppId "{{3C7A1B60-9F4E-4C1D-8E2A-5B7F6D2C4A11}"

[Setup]
AppId={#MyAppId}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher=Crestload
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}
AppUpdatesURL={#MyAppURL}
DefaultDirName={autopf}\Crestload
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
OutputDir=..\..\dist
OutputBaseFilename=Crestload-Setup-{#MyAppVersion}
SetupIconFile=crestload.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=no
AllowNoIcons=yes

[Languages]
Name: "chinesesimp"; MessagesFile: "ChineseSimplified.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "附加任务："; Flags: unchecked
Name: "addtopath"; Description: "把 Crestload 加入当前用户 PATH"; GroupDescription: "附加任务："

[Files]
Source: "..\..\dist\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName} 控制台"; Filename: "{app}\{#MyAppExeName}"; Parameters: "serve"; WorkingDir: "{userdocs}"; IconFilename: "{app}\{#MyAppExeName}"; Comment: "启动 Crestload Web 控制台"
Name: "{group}\{#MyAppName} 安装目录"; Filename: "{app}"; Comment: "打开安装目录"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Parameters: "serve"; WorkingDir: "{userdocs}"; Tasks: desktopicon
Name: "{group}\卸载 {#MyAppName}"; Filename: "{uninstallexe}"

[Registry]
Root: HKCU; Subkey: "Environment"; ValueType: expandsz; ValueName: "Path"; ValueData: "{olddata};{app}"; Tasks: addtopath; Check: NeedsAddPath('{app}')

[Run]
Filename: "{app}\{#MyAppExeName}"; Parameters: "serve"; WorkingDir: "{userdocs}"; Description: "启动 Crestload 控制台（浏览器访问 http://127.0.0.1:8089）"; Flags: postinstall nowait skipifsilent

[Code]
function NeedsAddPath(Param: string): Boolean;
var
  OrigPath: string;
begin
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', OrigPath) then
  begin
    Result := True;
    exit;
  end;
  Result := Pos(';' + Uppercase(Param) + ';', ';' + Uppercase(OrigPath) + ';') = 0;
end;
