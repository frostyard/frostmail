// Package conn resolves the desktop's local socket and file-save paths.
package conn

import (
	"github.com/frostyard/frostmail/internal/config"
)

// Socket refuses a legacy server selection before trying any socket.
// Keep the file intact so the user can recover the previous setting.
func Socket(getenv func(string) string) (string, error) {
	if err := config.CheckLocalDesktop(getenv); err != nil {
		return "", err
	}
	if socket := getenv("FROSTMAIL_SOCKET"); socket != "" {
		return socket, nil
	}
	return config.DefaultSocket(getenv)
}
