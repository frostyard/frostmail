package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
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
// no other file is replaced, even one made meanwhile. It touches nothing
// without such a selection: a file it cannot read stays, with the error. The
// user asks for it (ADR-0085).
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
		if err := renameNew(path, aside); !errors.Is(err, fs.ErrExist) {
			return err
		}
		aside = fmt.Sprintf("%s.server-%d", path, n)
	}
}

// renameNew renames from to to, and fails with fs.ErrExist when to exists.
// The kernel checks and renames in one step. A file system that cannot do
// that (some network ones) gives an error, and from stays.
func renameNew(from, to string) error {
	if err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
