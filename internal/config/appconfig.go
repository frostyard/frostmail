package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// ErrServerMode is CheckLocalDesktop's refusal of an app.json that still
// selects a server.
var ErrServerMode = errors.New("server mode was removed")

// CheckLocalDesktop refuses a retired server selection without changing
// the config file or opening a local mailbox. No file means local use.
func CheckLocalDesktop(getenv func(string) string) error {
	path, err := AppConfigFile(getenv)
	if err != nil {
		return err
	}
	return checkLocalDesktop(path)
}

func checkLocalDesktop(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg struct {
		LegacyServer string `json:"lodge"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if cfg.LegacyServer != "" {
		return fmt.Errorf("%w. To use only mail on this computer, move %s aside and reopen Frostmail. No server mail will be moved", ErrServerMode, path)
	}
	return nil
}

// SetAsideServerSelection renames an app.json that still selects a server,
// so that the next CheckLocalDesktop passes. The file keeps its bytes, and
// no earlier one is replaced. It touches nothing without such a selection:
// a file it cannot read stays, with the error. The user asks for it (ADR-0085).
func SetAsideServerSelection(getenv func(string) string) error {
	path, err := AppConfigFile(getenv)
	if err != nil {
		return err
	}
	err = checkLocalDesktop(path)
	if !errors.Is(err, ErrServerMode) {
		return err
	}
	aside := path + ".server"
	for n := 2; ; n++ {
		if _, err := os.Lstat(aside); errors.Is(err, fs.ErrNotExist) {
			return os.Rename(path, aside)
		} else if err != nil {
			return err
		}
		aside = fmt.Sprintf("%s.server-%d", path, n)
	}
}
