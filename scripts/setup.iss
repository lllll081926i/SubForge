[Setup]
AppId=org.subforge.studio
AppName=SubForge Studio
AppVersion={#Version}
AppVerName=SubForge Studio {#Version}
VersionInfoVersion={#Version}.0
AppPublisher=SubForge Contributors
AppPublisherURL=https://github.com/lllll081926i/SubForge
AppUpdatesURL=https://github.com/lllll081926i/SubForge/releases
PrivilegesRequired=lowest
DefaultDirName={localappdata}\Programs\SubForge
DisableProgramGroupPage=yes
UninstallDisplayIcon={app}\SubForge.exe
SetupIconFile=..\cmd\subforge\icon.ico
LicenseFile={#Payload}\LICENSE
WizardStyle=modern
#if TargetArch == "x64"
SetupArchitecture=x64
ArchitecturesAllowed=x64os
ArchitecturesInstallIn64BitMode=x64os
#else
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#endif
OutputDir=..\dist
OutputBaseFilename={#OutputStem}-setup
Compression=zip/fast
SolidCompression=no
CloseApplications=yes
RestartApplications=no
ChangesEnvironment=no

[Languages]
Name: "chinesesimp"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#Payload}\*"; DestDir: "{app}"; Excludes: "portable.flag"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{autoprograms}\SubForge Studio"; Filename: "{app}\SubForge.exe"; WorkingDir: "{app}"
Name: "{autodesktop}\SubForge Studio"; Filename: "{app}\SubForge.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Run]
Filename: "{app}\SubForge.exe"; WorkingDir: "{app}"; Description: "{cm:LaunchProgram,SubForge Studio}"; Flags: nowait postinstall skipifsilent
