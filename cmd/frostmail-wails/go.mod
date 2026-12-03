module github.com/frostyard/frostmail/cmd/frostmail-wails

go 1.27.4

require (
	github.com/Microsoft/go-winio v0.6.4
	github.com/frostyard/frostmail v0.0.0
	github.com/frostyard/std v0.5.1
	github.com/godbus/dbus/v5 v5.2.4
	github.com/wailsapp/wails/v3 v3.0.0
)

require (
	git.sr.ht/~jackmordaunt/go-toast/v2 v2.0.3 // indirect
	github.com/adrg/xdg v0.5.3 // indirect
	github.com/coder/websocket v1.8.15 // indirect
	github.com/emersion/go-message v0.18.2 // indirect
	github.com/frostyard/lodge/kit v0.6.0 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/tdewolff/parse/v2 v2.25.0 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/frostyard/frostmail => ../..

replace github.com/emersion/go-imap/v2 => ../../third_party/go-imap
