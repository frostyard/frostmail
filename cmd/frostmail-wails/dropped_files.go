package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	// Flatpak mounts the app's view of the document portal here, and also
	// exposes it at $XDG_RUNTIME_DIR/doc, where the portal names files.
	documentMount = "/run/flatpak/doc"
	// Stay below draft.attachData's 4 MiB chunk limit.
	dropChunkSize = 3 << 20
	dropFileLimit = 25_000_000 // maild's attachment limit, in bytes
)

// DroppedFileChunk holds the file's size and a chunk (base64 on the wire).
type DroppedFileChunk struct {
	Size int64  `json:"size"`
	Data []byte `json:"data"`
}

// ReadDroppedFile reads a chunk for a Flatpak compose window. Wails round
// trips drop paths through the page, so a path is not proof of a native
// drop. Accept only files under the app's document portal mount, never
// general paths the sandbox can see (including when home access is enabled).
func (s *Shell) ReadDroppedFile(ctx context.Context, path string, offset int64) (DroppedFileChunk, error) {
	w, err := window(ctx)
	if err != nil {
		return DroppedFileChunk{}, err
	}
	if !s.InFlatpak() || !strings.HasPrefix(w.Name(), "compose-") {
		return DroppedFileChunk{}, errors.New("only a Flatpak compose window reads dropped files")
	}
	rel, err := droppedDocument(path, s.h.getenv("XDG_RUNTIME_DIR"))
	if err != nil {
		return DroppedFileChunk{}, err
	}
	return readDroppedChunk(documentMount, rel, offset)
}

// droppedDocument maps either of the portal's path prefixes to a name
// relative to the one mount we open.
func droppedDocument(path, runtime string) (string, error) {
	mounts := []string{documentMount}
	if filepath.IsAbs(runtime) {
		mounts = append(mounts, filepath.Join(runtime, "doc"))
	}
	for _, mount := range mounts {
		if rel, ok := strings.CutPrefix(path, mount+"/"); ok && filepath.IsLocal(rel) && filepath.Clean(rel) == rel && rel != "." {
			return rel, nil
		}
	}
	return "", errors.New("the drop did not grant a document portal path; use Attach Files instead")
}

func readDroppedChunk(mount, rel string, offset int64) (DroppedFileChunk, error) {
	root, err := os.OpenRoot(mount)
	if err != nil {
		return DroppedFileChunk{}, fmt.Errorf("open the document portal mount: %w", err)
	}
	defer root.Close()
	// Keep symlinks inside the portal mount and do not block opening a FIFO.
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return DroppedFileChunk{}, fmt.Errorf("open the dropped file: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return DroppedFileChunk{}, fmt.Errorf("stat the dropped file: %w", err)
	}
	if !st.Mode().IsRegular() {
		return DroppedFileChunk{}, errors.New("the drop is not a regular file")
	}
	size := st.Size()
	if size == 0 || size > dropFileLimit {
		return DroppedFileChunk{}, fmt.Errorf("the dropped file must contain 1 to %d bytes", dropFileLimit)
	}
	if offset < 0 || offset >= size {
		return DroppedFileChunk{}, errors.New("the dropped file offset is out of range")
	}
	data := make([]byte, min(dropChunkSize, size-offset))
	if _, err = f.ReadAt(data, offset); err != nil {
		return DroppedFileChunk{}, fmt.Errorf("read the dropped file: %w", err)
	}
	return DroppedFileChunk{Size: size, Data: data}, nil
}
