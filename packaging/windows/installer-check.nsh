; The names of a check build of the Windows installer
; (FROSTMAIL_INSTALLER_CHECK=1 scripts/windows-installer.sh;
; docs/design/desktop.md, Windows). frostmail.nsi includes this file ahead
; of installer.nsh, whose names it replaces, so that an install of the
; check leaves a real install on the same machine alone: its name, its
; program's name, its entry in Settings > Apps, its toast scheme, the
; Tauri install it would take over, the NSGo activator it would remove,
; and the folder it takes for the mail's are the check's own. FM_CHECK
; leaves out the 2 steps that have no name to change: maild's -autostart
; on, and the removal of the Run key's Frostmail value. It starts the
; check's maild only when the installer's environment names a pipe and a
; data folder for it (FROSTMAIL_SOCKET, FROSTMAIL_DATA_DIR), and it lets
; the environment say that there is no WebView2 runtime
; (FROSTMAIL_CHECK_NO_WEBVIEW2), to show the refusal.
;
; The app's own notification name is a test instance's
; (cmd/frostmail-wails/desktop_windows.go): a check's client runs with
; FROSTMAIL_INSTANCE set, and the app's own name is never the check's to
; remove.

!define FM_CHECK
!define FM_TOAST_SCHEME "frostmail-toast-check"
!define FM_TAURI_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Frostmail Check"
!define FM_TAURI_VENDOR_KEY "Software\frostyard-check"
!define FM_DATA_ROOT "$LOCALAPPDATA\Frostmail Check"
!define FM_NAME "Frostmail Check"
!define FM_EXE "Frostmail Check.exe"
!define FM_APP_ID "org.frostyard.Frostmail.Check"
!define FM_WAILS_ID "Frostmail-test"
!define FM_NSGO_ACTIVATOR "{cbc19a5f-636e-5e59-b271-604512d62628}"
