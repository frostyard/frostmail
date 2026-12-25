package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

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
		return fmt.Errorf("server mode was removed. To use only mail on this computer, move %s aside and reopen Frostmail. No server mail will be moved", path)
	}
	return nil
}
