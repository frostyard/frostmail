; Frostmail's Windows installer: the Wails client, maild, mailctl, the
; notifier and the toast's icon, for 1 user, with no administrator rights
; (scripts/windows-installer.sh compiles it; docs/design/desktop.md,
; Windows; plan 0022, Phase 4).
;
; This file is the installer's frame: its pages, the files, the entry in
; Settings > Apps, the shortcuts, the stop of what runs from the folder,
; and the refusal on a computer with no WebView2 runtime. Frostmail's own
; steps are installer.nsh's.
;
; The script sets, with -D:
;   FM_VERSION       MAJOR.MINOR.PATCH
;   FM_SRC           the folder with the 5 files to install
;   FM_OUTFILE       the installer to write
;   FM_ICON          the installer's and the uninstaller's icon
;   FM_CHECK_NAMES   for a check of the installer (installer-check.nsh)
;   FM_DELETE_SILENT IDYES for the check whose silent uninstall deletes
;                    the check's mail
; Paths are absolute, with forward slashes: makensis reads this file from
; its own folder, on Linux and on Windows.

Unicode true
; DeleteRegKey /ifempty looks at a key's values from NSIS 3.06 on: an
; older compiler's uninstaller would delete a key that still holds some.
!if ${NSIS_PACKEDVERSION} < 0x03006000
  !error "Compile with NSIS 3.06 or later"
!endif
!ifndef FM_VERSION
  !error "FM_VERSION is not set: scripts/windows-installer.sh compiles this script"
!endif
!ifndef FM_SRC
  !error "FM_SRC is not set: scripts/windows-installer.sh compiles this script"
!endif
!ifndef FM_OUTFILE
  !error "FM_OUTFILE is not set: scripts/windows-installer.sh compiles this script"
!endif
!ifndef FM_ICON
  !error "FM_ICON is not set: scripts/windows-installer.sh compiles this script"
!endif

; Only a check's silent uninstall may answer yes to deleting the mail: a
; real installer's keeps it.
!ifdef FM_DELETE_SILENT
  !ifndef FM_CHECK_NAMES
    !error "FM_DELETE_SILENT is a check's alone (FM_CHECK_NAMES): a real installer's silent uninstall keeps the mail"
  !endif
!endif

ManifestDPIAware true
SetCompressor /SOLID lzma

!ifdef FM_CHECK_NAMES
  !include "installer-check.nsh"
!endif
!include "installer.nsh"

!define FM_UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${FM_APP_ID}"
; WebView2's runtime, as Microsoft's updater records it: for the computer
; (this installer is a 32-bit program, so Windows shows it the 32-bit
; registry, where the updater writes) and for the user.
!define FM_WEBVIEW2_KEY "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "${FM_NAME}" "${FM_NAME}"
OutFile "${FM_OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\${FM_NAME}"
; Install again where the app is: the folder the user chose before, or the
; one an earlier installer of Frostmail's took, whose entry has this name.
InstallDirRegKey HKCU "${FM_UNINSTALL_KEY}" "InstallLocation"
RequestExecutionLevel user
BrandingText " "

!define MUI_ICON "${FM_ICON}"
!define MUI_UNICON "${FM_ICON}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${FM_EXE}"
; The finish page's second box makes the desktop shortcut, so a silent
; install makes none.
!define MUI_FINISHPAGE_SHOWREADME ""
!define MUI_FINISHPAGE_SHOWREADME_NOTCHECKED
!define MUI_FINISHPAGE_SHOWREADME_TEXT "Create a desktop shortcut"
!define MUI_FINISHPAGE_SHOWREADME_FUNCTION FmDesktopShortcut
!include "MUI2.nsh"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

VIProductVersion "${FM_VERSION}.0"
VIAddVersionKey /LANG=${LANG_ENGLISH} "ProductName" "${FM_NAME}"
VIAddVersionKey /LANG=${LANG_ENGLISH} "CompanyName" "Frostyard"
VIAddVersionKey /LANG=${LANG_ENGLISH} "LegalCopyright" "Copyright (c) 2026 Brian Ketelsen"
VIAddVersionKey /LANG=${LANG_ENGLISH} "ProductVersion" "${FM_VERSION}"
VIAddVersionKey /LANG=${LANG_ENGLISH} "FileVersion" "${FM_VERSION}"
VIAddVersionKey /LANG=${LANG_ENGLISH} "FileDescription" "${FM_NAME} Setup"

; Sets $R0 to the version of the WebView2 runtime the computer or the user
; has, or to "" with none. The client's windows are WebView2's, so without
; a runtime the app shows nothing. The installer downloads nothing: it
; says what is missing and stops (the owner's choice, plan 0022).
Function FmWebView2
  !ifdef FM_CHECK
    ; A check can be told that there is no runtime, to show the refusal.
    ReadEnvStr $R0 FROSTMAIL_CHECK_NO_WEBVIEW2
    ${If} $R0 != ""
      StrCpy $R0 ""
      Return
    ${EndIf}
  !endif
  ReadRegStr $R0 HKLM "${FM_WEBVIEW2_KEY}" "pv"
  ${If} $R0 == ""
  ${OrIf} $R0 == "0.0.0.0"
    ReadRegStr $R0 HKCU "${FM_WEBVIEW2_KEY}" "pv"
  ${EndIf}
  ${If} $R0 == "0.0.0.0"
    StrCpy $R0 ""
  ${EndIf}
FunctionEnd

Function .onInit
  Call FmWebView2
  ${If} $R0 == ""
    MessageBox MB_OK|MB_ICONSTOP "${FM_NAME} needs the Microsoft Edge WebView2 Runtime, which this computer does not have. Install it from Microsoft, then run this installer again." /SD IDOK
    SetErrorLevel 3
    Quit
  ${EndIf}
  !insertmacro FM_INIT
FunctionEnd

; Stops what runs from $INSTDIR: the app, and maild, which holds the mail's
; lock and its own file. It asks first unless the install is silent.
!define FM_PS_RUNNING "$$d = $$env:FM_CLOSE_DIR.TrimEnd('\') + '\'; $$p = @(Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$d, [StringComparison]::OrdinalIgnoreCase) -and $$_.ProcessId -ne $$PID })"
!macro FM_CLOSE_APP un
Function ${un}FmCloseApp
  Push $0
  Push $1
  StrCpy $0 "$WINDIR\Sysnative\WindowsPowerShell\v1.0\powershell.exe"
  ${IfNot} ${FileExists} "$0"
    StrCpy $0 "$SYSDIR\WindowsPowerShell\v1.0\powershell.exe"
  ${EndIf}
  ${If} ${FileExists} "$0"
    System::Call 'Kernel32::SetEnvironmentVariable(t "FM_CLOSE_DIR", t "$INSTDIR")'
    ${IfNot} ${Silent}
      nsExec::Exec `"$0" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "${FM_PS_RUNNING}; if ($$p.Count) { exit 2 }"`
      Pop $1
      ${If} $1 == "2"
        MessageBox MB_OKCANCEL|MB_ICONEXCLAMATION "${FM_NAME} is running. Close it and continue?" IDOK fm_close
        Quit
        fm_close:
      ${EndIf}
    ${EndIf}
    nsExec::Exec `"$0" -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "${FM_PS_RUNNING}; $$p | ForEach-Object { Stop-Process -Id $$_.ProcessId -Force -ErrorAction SilentlyContinue }; for ($$i = 0; $$i -lt 50; $$i++) { ${FM_PS_RUNNING}; if (-not $$p.Count) { break }; Start-Sleep -Milliseconds 200 }"`
    Pop $1
  ${EndIf}
  Pop $1
  Pop $0
FunctionEnd
!macroend
!insertmacro FM_CLOSE_APP ""
!insertmacro FM_CLOSE_APP "un."

Function FmDesktopShortcut
  SetOutPath "$INSTDIR"
  CreateShortCut "$DESKTOP\${FM_NAME}.lnk" "$INSTDIR\${FM_EXE}"
FunctionEnd

Section "" FmFiles
  Call FmCloseApp
  SetOutPath "$INSTDIR"
  ; The 5 files of an install. The notifier starts frostmail.exe beside
  ; it, which is this name: Windows' file names ignore case.
  File "/oname=${FM_EXE}" "${FM_SRC}/frostmail.exe"
  File "${FM_SRC}/maild.exe"
  File "${FM_SRC}/mailctl.exe"
  File "${FM_SRC}/frostmail-notify.exe"
  File "${FM_SRC}/frostmail.png"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  ; A new shortcut: an earlier installer's carries properties of its own.
  Delete "$SMPROGRAMS\${FM_NAME}.lnk"
  CreateShortCut "$SMPROGRAMS\${FM_NAME}.lnk" "$INSTDIR\${FM_EXE}"
  WriteRegStr HKCU "${FM_UNINSTALL_KEY}" "DisplayName" "${FM_NAME}"
  WriteRegStr HKCU "${FM_UNINSTALL_KEY}" "DisplayVersion" "${FM_VERSION}"
  WriteRegStr HKCU "${FM_UNINSTALL_KEY}" "Publisher" "Frostyard"
  WriteRegStr HKCU "${FM_UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${FM_EXE}"
  WriteRegStr HKCU "${FM_UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${FM_UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${FM_UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${FM_UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${FM_UNINSTALL_KEY}" "NoRepair" 1
  !insertmacro FM_INSTALL
SectionEnd

; The size Settings > Apps shows, once the first section's is known.
Section "-FmSize"
  SectionGetSize ${FmFiles} $0
  WriteRegDWORD HKCU "${FM_UNINSTALL_KEY}" "EstimatedSize" $0
SectionEnd

Section "Uninstall"
  Call un.FmCloseApp
  ; An uninstaller left in a folder that a later install moved away from
  ; removes its own files alone: the registrations and the shortcuts are
  ; then the install's in InstallLocation.
  ReadRegStr $0 HKCU "${FM_UNINSTALL_KEY}" "InstallLocation"
  ${If} $0 == $INSTDIR
    !insertmacro FM_UNINSTALL
    Delete "$SMPROGRAMS\${FM_NAME}.lnk"
    Delete "$DESKTOP\${FM_NAME}.lnk"
    DeleteRegKey HKCU "${FM_UNINSTALL_KEY}"
  ${EndIf}
  ; What the installer put there alone, never the folder's other files.
  Delete "$INSTDIR\${FM_EXE}"
  Delete "$INSTDIR\maild.exe"
  Delete "$INSTDIR\mailctl.exe"
  Delete "$INSTDIR\frostmail-notify.exe"
  Delete "$INSTDIR\frostmail.png"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
