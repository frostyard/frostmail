//go:build linux

package scripts_test

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestBumpVerifiesInPersistentWorktreeAndCleansIt(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp(account.HomeDir, "frostmail bump test ")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	home, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(home, ".cache")
	if err := os.Mkdir(cache, 0o700); err != nil {
		t.Fatal(err)
	}

	const candidate, release = "v0.0.0-rc.1", "v0.0.0"
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1"}
	work := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		cmd.Env = env
		out, code := runScript(t, cmd)
		if code != 0 {
			t.Fatalf("git %v: %s", args, out)
		}
		return out
	}
	git(work, "init", "-q", "-b", "main")
	// The candidate has only a verify target, with the old export test's
	// requirement that the checkout itself is outside /tmp and /var/tmp.
	writeFile(t, work, "Makefile", `verify:
	@pwd -P > "$$BUMP_OBSERVED"
	@case "$$(pwd -P)/" in /tmp/*|/var/tmp/*) echo "checkout is on temporary storage"; exit 1 ;; esac
	@if [ "$$BUMP_FAIL" = yes ]; then touch generated; echo "fixture verify failed"; exit 7; fi
	@echo "fixture verify passed"
`)
	git(work, "add", "Makefile")
	git(work, "-c", "user.name=Test", "-c", "user.email=test@example.test", "-c", "core.hooksPath=/dev/null",
		"commit", "-qm", "Candidate fixture", "--no-gpg-sign")
	git(work, "update-ref", "refs/tags/"+candidate, "HEAD")
	remote := filepath.Join(t.TempDir(), "origin.git")
	git(work, "clone", "-q", "--bare", ".", remote)
	git(work, "remote", "add", "origin", remote)
	// Allow verify to finish, but never create a release tag or push it.
	writeFile(t, work, ".git/refs/tags/"+release+".lock", "")
	git(work, "config", "user.name", "Test")
	git(work, "config", "user.email", "test@example.test")
	git(work, "config", "tag.gpgSign", "false")
	writeFile(t, work, "Makefile", readFile(t, "..", "Makefile"))

	xdg := filepath.Join(home, "custom cache")
	if err := os.Mkdir(xdg, 0o700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "cache alias")
	if err := os.Symlink("/tmp", alias); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, xdg, base, fail, want string }{
		{"successful verify", xdg, xdg, "no", "fixture verify passed"},
		{"failing verify with a temporary cache symlink", alias, cache, "yes", "fixture verify failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := filepath.Join(t.TempDir(), "observed")
			cmd := exec.CommandContext(t.Context(), "make", "bump", "CANDIDATE="+candidate)
			cmd.Dir = work
			cmd.Env = append(env, "XDG_CACHE_HOME="+tc.xdg, "TMPDIR=/tmp", "BUMP_OBSERVED="+observed, "BUMP_FAIL="+tc.fail)
			out, code := runScript(t, cmd)
			if code == 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("bump exit = %d, want %q in:\n%s", code, tc.want, out)
			}
			if tc.fail == "no" && !strings.Contains(out, "refs/tags/"+release+".lock") {
				t.Fatalf("verify passed but bump did not reach the tag lock:\n%s", out)
			}
			dir := strings.TrimSpace(readFile(t, filepath.Dir(observed), filepath.Base(observed)))
			if filepath.Dir(dir) != tc.base {
				t.Errorf("candidate worktree = %q, want it under %q", dir, tc.base)
			}
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				t.Errorf("candidate worktree was not removed: stat %q = %v", dir, err)
			}
			if out := git(work, "worktree", "list", "--porcelain"); strings.Count(out, "worktree ") != 1 {
				t.Errorf("candidate worktree remained registered:\n%s", out)
			}
		})
	}
}
