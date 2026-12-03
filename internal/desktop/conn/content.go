package conn

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
)

// MaxDownload is the most an attachment or a message downloaded from
// lodge's content node may be.
const MaxDownload = 128 << 20

// downloadClient follows no redirect, and gives up after two minutes.
var downloadClient = &http.Client{
	Timeout:       120 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ContentOrigin asks lodge for its content node, and derives its usual
// name when lodge cannot say.
func (l Lodge) ContentOrigin(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.origin+"/lodge/apps", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Origin", l.origin)
	asked, err := func() (string, error) {
		resp, err := downloadClient.Do(req)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("lodge answered %s", resp.Status)
		}
		var apps struct {
			ContentOrigin string `json:"contentOrigin"`
		}
		if err := json.UnmarshalRead(resp.Body, &apps); err != nil {
			return "", err
		}
		if apps.ContentOrigin == "" {
			return "", errNoContentOrigin
		}
		parsed, err := ParseLodge(apps.ContentOrigin)
		if err != nil {
			return "", err
		}
		return parsed.Origin(), nil
	}()
	switch {
	case err == nil:
		return asked, nil
	case errors.Is(err, errNoContentOrigin):
		return "", err
	}
	slog.Warn("lodge's /lodge/apps; deriving the content origin", "err", err)
	return l.DerivedContentOrigin()
}

var errNoContentOrigin = errors.New("lodge serves no content origin for mail")

// fetch reads <contentOrigin>/mail/<contentPath>, at most MaxDownload
// bytes of it.
func (l Lodge) fetch(ctx context.Context, contentPath, what string) ([]byte, error) {
	return l.fetchLimited(ctx, contentPath, what, MaxDownload)
}

// fetchLimited reads <contentOrigin>/mail/<contentPath>, at most limit
// bytes of it. An answer that says it is longer is refused unread, and one
// that does not say is read no further than a byte past the limit.
func (l Lodge) fetchLimited(ctx context.Context, contentPath, what string, limit int64) ([]byte, error) {
	if strings.HasPrefix(contentPath, "/") || strings.Contains(contentPath, "..") || strings.ContainsAny(contentPath, "?#") {
		return nil, fmt.Errorf("not a content path: %s", contentPath)
	}
	origin, err := l.ContentOrigin(ctx)
	if err != nil {
		return nil, err
	}
	url := origin + "/mail/" + contentPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	if resp.ContentLength > limit {
		return nil, tooLarge(what, limit)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if int64(len(data)) > limit {
		return nil, tooLarge(what, limit)
	}
	return data, nil
}

func tooLarge(what string, limit int64) error {
	if limit >= 1<<20 {
		return fmt.Errorf("%s is over %d MiB", what, limit>>20)
	}
	return fmt.Errorf("%s is over %d bytes", what, limit)
}

// ReadPart reads a part maild named (message.part) into memory, at most
// limit bytes of it, for what the app shows itself, as a thumbnail: over
// lodge's content node when lodge is set, else from maild's parts cache
// under cacheDir. The limit holds whatever size the part's metadata gave:
// no more than a byte past it is read from either.
func ReadPart(ctx context.Context, lodge *Lodge, cacheDir string, f *api.PartFile, limit int64) ([]byte, error) {
	if lodge != nil {
		if f.ContentPath == nil {
			return nil, errors.New("lodge gave no content path")
		}
		return lodge.fetchLimited(ctx, *f.ContentPath, f.Filename, limit)
	}
	rel := filepath.FromSlash(f.Path)
	if !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("not a path in the parts cache: %s", f.Path)
	}
	file, err := os.Open(filepath.Join(cacheDir, "parts", rel)) //nolint:gosec // a part of the cache
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, tooLarge(f.Filename, limit)
	}
	return data, nil
}

// Download fetches a part from lodge's content node into dir, under a
// name that stays in it, and returns the file's path.
func (l Lodge) Download(ctx context.Context, dir, contentPath, filename string) (string, error) {
	data, err := l.fetch(ctx, contentPath, filename)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, SafeName(filename))
	return path, writeNew(path, data)
}

// SaveTo fetches a message maild named on the content node into path, the
// file the user chose, replacing it.
func (l Lodge) SaveTo(ctx context.Context, contentPath, path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("not an absolute path: %s", path)
	}
	data, err := l.fetch(ctx, contentPath, filepath.Base(path))
	if err != nil {
		return err
	}
	return writeNew(path, data)
}

// SafeName is a file name that stays in its directory: no separators, no
// leading dot, no control characters.
func SafeName(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == '/' || r == '\\' || r == ':' {
			return '_'
		}
		return r
	}, name)
	trimmed := strings.TrimLeft(strings.TrimSpace(cleaned), ".")
	if trimmed == "" {
		return "attachment"
	}
	return trimmed
}

// writeNew puts data at path through a temporary file of its own, readable
// by the user only: two downloads to one path cannot share it, and it
// replaces no file beside path.
func writeNew(path string, data []byte) error {
	return WriteFrom(path, bytes.NewReader(data))
}

// WriteFrom puts what src holds at path, the file the user chose, readable
// by the user only. It writes a temporary file of its own beside path and
// puts it in path's place once every byte is written and the file is
// closed, so a copy that fails leaves the file that was at path as it was,
// and leaves no file of its own.
func WriteFrom(path string, src io.Reader) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("not an absolute path: %s", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".download-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replaceFile(tmp.Name(), path)
}
