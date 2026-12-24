// Package conn resolves the desktop's local socket and file-save paths.
package conn

import (
	"fmt"

	"github.com/frostyard/frostmail/internal/config"
)

// Socket refuses a legacy server selection before trying any socket.
// Keep the file intact so the user can recover the previous setting.
func Socket(getenv func(string) string) (string, error) {
	path, err := config.AppConfigFile(getenv)
	if err != nil {
		return "", err
	}
	mode, err := config.ReadMode(path)
	if err != nil {
		return "", err
	}
	if mode == config.ModeLodge {
		return "", fmt.Errorf("server mode was removed. To use only mail on this computer, move %s aside and reopen Frostmail. No server mail will be moved", path)
	}
	if socket := getenv("FROSTMAIL_SOCKET"); socket != "" {
		return socket, nil
	}
	return config.DefaultSocket(getenv)
}
