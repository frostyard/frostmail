package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"
)

// startMaildTimeout is above the sum of the launcher's own bounds.
const startMaildTimeout = 90 * time.Second

// startFlatpakMaild runs the Flatpak's launcher (packaging/flatpak/frostmail.sh)
// to start maild without a window. The launcher has the portal start maild in
// a sandbox of its own, so maild outlives this one.
func startFlatpakMaild(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, startMaildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "frostmail", "--start-maild")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	// A process that keeps stderr open must not hold the call.
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("start maild: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return nil
}
