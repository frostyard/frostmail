package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/desktop/conn"
	"github.com/frostyard/frostmail/internal/desktop/mail"
)

// A thumbnail's bounds, in pixels: what the reader draws beside an image
// attachment.
const thumbWidth, thumbHeight = 320, 185

// SavePart saves a part maild decoded (message.part) to a file the user
// chooses, and answers whether one was saved: false when the user cancels.
// The shell shows the save dialog, GTK's, which in the Flatpak is the file
// chooser portal's, so the destination is the user's choice and never a
// path the page names. filename is the name the dialog starts with.
func (s *Shell) SavePart(ctx context.Context, path string, contentPath *string, filename string) (bool, error) {
	w, err := window(ctx)
	if err != nil {
		return false, err
	}
	name := conn.SafeName(filename)
	dest, err := s.h.app.Dialog.SaveFile().AttachToWindow(w).SetFilename(name).CanCreateDirectories(true).PromptForSingleSelection()
	if err != nil || dest == "" {
		// A cancelled dialog is no error to the user.
		return false, nil
	}
	return true, s.h.savePart(ctx, path, contentPath, dest)
}

// savePart copies a part to dest, the file the user chose: from maild's
// parts cache, or from lodge's content node for a maild behind lodge.
func (h *host) savePart(ctx context.Context, path string, contentPath *string, dest string) error {
	target, err := h.target()
	if err != nil {
		return err
	}
	if target.Lodge != nil {
		if contentPath == nil {
			return errors.New("maild did not name the part on lodge's content node")
		}
		return target.Lodge.SaveTo(ctx, *contentPath, dest)
	}
	full, err := h.localPart(path)
	if err != nil {
		return err
	}
	return copyFile(full, dest)
}

// target is the maild the app is set to reach, read while no change of
// mode runs.
func (h *host) target() (conn.Target, error) {
	h.mode.RLock()
	defer h.mode.RUnlock()
	return conn.TargetFrom(h.getenv)
}

// localPart resolves a part's path inside this machine's parts cache.
func (h *host) localPart(path string) (string, error) {
	paths, err := config.Resolve(h.getenv)
	if err != nil {
		return "", err
	}
	full, status := resolvePart(filepath.Join(paths.CacheDir, "parts"), path, false)
	if status != http.StatusOK {
		return "", fmt.Errorf("no such part in the cache: %s (%d)", path, status)
	}
	return full, nil
}

// copyFile writes src's bytes to dest, replacing it. It writes dest itself
// and makes no file beside it: in the Flatpak dest is the document
// portal's, the one file the app may write there.
func copyFile(src, dest string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if info, err := in.Stat(); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", filepath.Base(src))
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	_, err = io.Copy(out, in)
	return err
}

// PartThumbnail answers a small picture of an image part, as a data: URL
// of a PNG at most 320 by 185: the reader shows it beside the attachment.
// The part is read up to mail.MaxPreviewBytes and decoded only when its
// header says it is small enough (mail.Thumbnail); the page gets pixels
// the shell drew, never the part's own bytes.
func (s *Shell) PartThumbnail(ctx context.Context, path string, contentPath *string) (string, error) {
	return s.h.partThumbnail(ctx, path, contentPath)
}

func (h *host) partThumbnail(ctx context.Context, path string, contentPath *string) (string, error) {
	target, err := h.target()
	if err != nil {
		return "", err
	}
	var raw []byte
	if target.Lodge != nil {
		f := &api.PartFile{Path: path, Filename: filepath.Base(filepath.FromSlash(path)), ContentPath: contentPath}
		raw, err = conn.ReadPart(ctx, target.Lodge, "", f, mail.MaxPreviewBytes)
	} else {
		var full string
		if full, err = h.localPart(path); err == nil {
			raw, err = readLimited(full, mail.MaxPreviewBytes)
		}
	}
	if err != nil {
		return "", err
	}
	pic, err := mail.Thumbnail(raw, thumbWidth, thumbHeight)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, pic); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// readLimited reads a file of at most limit bytes.
func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", filepath.Base(path), limit)
	}
	return data, nil
}
