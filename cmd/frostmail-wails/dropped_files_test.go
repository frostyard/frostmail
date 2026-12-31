package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDroppedDocument(t *testing.T) {
	const run = "/run/user/1000"
	const rel = "abcd1234/notes.txt"
	for _, mount := range []string{documentMount, run + "/doc"} {
		if got, err := droppedDocument(mount+"/"+rel, run); err != nil || got != rel {
			t.Errorf("droppedDocument on %q = %q, %v; want %q", mount, got, err, rel)
		}
	}
	for _, path := range []string{
		"/home/user/notes.txt", "doc/" + rel, run + "/documents/" + rel,
		documentMount + "/../notes.txt", documentMount + "-other/" + rel,
	} {
		if got, err := droppedDocument(path, run); err == nil {
			t.Errorf("droppedDocument(%q) = %q; want refusal", path, got)
		}
	}
}

func TestReadDroppedChunk(t *testing.T) {
	mount := t.TempDir()
	const name = "notes.txt"
	want := append(bytes.Repeat([]byte{'a'}, dropChunkSize), 'b', 'c')
	if err := os.WriteFile(filepath.Join(mount, name), want, 0600); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{0, dropChunkSize} {
		got, err := readDroppedChunk(mount, name, int64(offset))
		if err != nil {
			t.Fatal(err)
		}
		part := want[offset:min(len(want), offset+dropChunkSize)]
		if got.Size != int64(len(want)) || !bytes.Equal(got.Data, part) {
			t.Errorf("chunk at %d: size field = %d, data len = %d; want %d and %d", offset, got.Size, len(got.Data), len(want), len(part))
		}
	}
	if _, err := readDroppedChunk(mount, name, int64(len(want))); err == nil {
		t.Error("read at end of file was not refused")
	}
}

func TestReadDroppedChunkLeavesSizePolicyToMaild(t *testing.T) {
	mount := t.TempDir()
	const name = "large.bin"
	const size = 30_000_000
	path := filepath.Join(mount, name)
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	got, err := readDroppedChunk(mount, name, 0)
	if err != nil || got.Size != size || len(got.Data) != dropChunkSize {
		t.Errorf("first chunk of %d byte file = size %d, chunk length %d, %v", size, got.Size, len(got.Data), err)
	}
}

func TestReadDroppedChunkRefusesOutsideMountAndNonFiles(t *testing.T) {
	mount := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(mount, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(mount, "dir"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link", "dir"} {
		if _, err := readDroppedChunk(mount, name, 0); err == nil {
			t.Errorf("read of %q was not refused", name)
		}
	}
}
