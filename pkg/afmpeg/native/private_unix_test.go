//go:build unix

package native

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

func TestCheckPrivate_owners(t *testing.T) {
	t.Parallel()

	const rootOwned = "/usr"

	me, mine := os.Geteuid(), t.TempDir()
	if me == 0 {
		t.Skip("root may own the cache of any user")
	}

	if err := os.Chmod(mine, 0o700); err != nil { //nolint:gosec // a directory needs its x bit
		t.Fatal(err)
	}

	if err := checkPrivate(mine, me); err != nil {
		t.Errorf("a directory of our own: %v", err)
	}

	if err := checkPrivate(mine, me+1); err == nil || !strings.Contains(err.Error(), "another user") {
		t.Errorf("another user's directory: err = %v, want it refused", err)
	}

	if info, err := os.Stat(rootOwned); err != nil || info.Sys().(*syscall.Stat_t).Uid != 0 {
		t.Skip(rootOwned + " isn't root's here")
	}

	if err := checkPrivate(rootOwned, me); err != nil {
		t.Errorf("a directory that root owns: %v", err)
	}

	// Whoever owns the link can point it elsewhere.
	link := filepath.Join(mine, "link")
	if err := os.Symlink(rootOwned, link); err != nil {
		t.Fatal(err)
	}

	if err := checkPrivate(link, me+1); err == nil {
		t.Error("another user's link to a trusted directory was accepted")
	}
}

// cacheIn points the cache at a new directory below one of mode above.
func cacheIn(t *testing.T, above os.FileMode) string {
	t.Helper()

	base := filepath.Join(t.TempDir(), "above")
	if err := os.MkdirAll(filepath.Join(base, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}

	chmod(t, base, above)

	return filepath.Join(base, "cache")
}

func chmod(t *testing.T, name string, mode os.FileMode) {
	t.Helper()

	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}

func TestCacheDriver_ChecksTheDirectoriesAbove(t *testing.T) {
	for name, tc := range map[string]struct {
		mode os.FileMode
		ok   bool
	}{
		"private":                  {0o755, true},
		"open to everyone":         {0o777, false},
		"sticky, open to everyone": {0o777 | os.ModeSticky, true},
	} {
		dir := cacheIn(t, tc.mode)
		link := filepath.Join(t.TempDir(), "link")

		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}

		for _, cache := range []string{dir, link} {
			t.Setenv("XDG_CACHE_HOME", cache)

			if _, err := cacheDriver("drv", []byte("x"), false); (err == nil) != tc.ok {
				t.Errorf("%s: err = %v, want accepted %v", name, err, tc.ok)
			}
		}
	}
}

// Every directory a link leads through is checked, not only those at the two ends.
func TestCheckPrivate_FollowsEveryLink(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		open os.FileMode
		ok   bool
		dir  func(base string) string
	}{
		{"through an open directory", 0o777, false, func(base string) string { return base + "/first" }},
		{"through a private directory", 0o755, true, func(base string) string { return base + "/first" }},
		{"relative link through an open directory", 0o777, false, func(base string) string { return base + "/relative" }},
		{"up from where a link leads", 0o777, false, func(base string) string { return base + "/inner/../mid" }},
		{"a link to itself", 0o755, false, func(base string) string { return base + "/loop" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()

			for _, d := range []string{"real", "open/inner"} {
				if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
					t.Fatal(err)
				}
			}

			for link, target := range map[string]string{
				"open/mid": base + "/real", "first": base + "/open/mid", "relative": "open/mid",
				"mid": base + "/real", "inner": base + "/open/inner", "loop": "loop",
			} {
				if err := os.Symlink(target, filepath.Join(base, link)); err != nil {
					t.Fatal(err)
				}
			}

			chmod(t, filepath.Join(base, "real"), 0o700)
			chmod(t, filepath.Join(base, "open"), tc.open)

			if err := checkPrivate(tc.dir(base), os.Geteuid()); (err == nil) != tc.ok {
				t.Errorf("err = %v, want accepted %v", err, tc.ok)
			}
		})
	}
}

func TestReadOwnedLink_RefusesAnotherUsers(t *testing.T) {
	t.Parallel()

	me := os.Geteuid()
	if me == 0 {
		t.Skip("root is always trusted")
	}

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink("/usr", link); err != nil {
		t.Fatal(err)
	}

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}

	if target, err := readOwnedLink(link, info, me); err != nil || target != "/usr" {
		t.Errorf("our own link: %q, %v", target, err)
	}

	if _, err := readOwnedLink(link, info, me+1); err == nil {
		t.Error("another user's link was accepted")
	}
}

func TestCheckPrivate_RelativePath(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "open", "cache"), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Chdir(filepath.Join(base, "open"))

	if err := checkPrivate("cache", os.Geteuid()); err != nil {
		t.Error(err)
	}

	chmod(t, filepath.Join(base, "open"), 0o777)

	if err := checkPrivate("cache", os.Geteuid()); err == nil {
		t.Error("accepted below an open directory")
	}
}

func TestOthersCannotReplaceIn(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		mode     os.FileMode
		uid, gid uint32
		want     bool
	}{
		{0o775, 1000, 1000, true},
		{0o775, 1000, 100, false},
		{0o777, 1000, 1000, false},
		{0o757, 1000, 1000, false},
		{0o777 | os.ModeSticky, 0, 0, true},
	} {
		if got := othersCannotReplaceIn(tc.mode, &syscall.Stat_t{Uid: tc.uid, Gid: tc.gid}); got != tc.want {
			t.Errorf("%v, owner %d, group %d: %v, want %v", tc.mode, tc.uid, tc.gid, got, tc.want)
		}
	}
}

// Even its own private group may not write to the cache itself.
func TestCacheDriver_RefusesACacheOpenToItsGroup(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	path, err := cacheDriver("drv", []byte("x"), false)
	if err != nil {
		t.Fatal(err)
	}

	chmod(t, filepath.Dir(path), 0o775)

	if _, err := cacheDriver("drv", []byte("x"), false); err == nil {
		t.Error("accepted")
	}
}

// Sticky is accepted only above the cache.
func TestCacheDriver_RefusesAnOpenStickyCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	path, err := cacheDriver("drv", []byte("x"), false)
	if err != nil {
		t.Fatal(err)
	}

	chmod(t, filepath.Dir(path), 0o777|os.ModeSticky)

	if _, err := cacheDriver("drv", []byte("x"), false); err == nil {
		t.Error("accepted")
	}
}

func TestCacheDriver_ReplacesAFileItCannotTrust(t *testing.T) {
	data := []byte("x")

	for name, change := range map[string]func(path string) error{
		"open to its group": func(path string) error { return os.Chmod(path, 0o775) },
		"open to everyone":  func(path string) error { return os.Chmod(path, 0o757) },
		"a link to the same bytes": func(path string) error {
			other := filepath.Join(t.TempDir(), "other")

			return errors.Join(os.WriteFile(other, data, 0o600), os.Remove(path), os.Symlink(other, path))
		},
	} {
		t.Setenv("XDG_CACHE_HOME", t.TempDir())

		path, err := cacheDriver("drv", data, false)
		if err != nil {
			t.Fatal(err)
		}

		if err := change(path); err != nil {
			t.Fatal(err)
		}

		if again, err := cacheDriver("drv", data, false); err != nil || again != path {
			t.Fatalf("%s: %q, %v", name, again, err)
		}

		if info, err := os.Lstat(path); err != nil || info.Mode() != driverExecPerm {
			t.Errorf("%s: left as %v, %v", name, info.Mode(), err)
		}
	}
}

func TestOwnFile_RefusesAnotherUsers(t *testing.T) {
	t.Parallel()

	me := os.Geteuid()
	if me == 0 {
		t.Skip("root is always trusted")
	}

	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if !ownFile(path, me) || ownFile(path, me+1) {
		t.Error("want our own file trusted and another user's not")
	}

	private := filepath.Join(t.TempDir(), "d")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}

	if ownFile(private, me) {
		t.Error("a directory was taken for a file")
	}
}

func TestNewFromRelease_SharedCache(t *testing.T) {
	orig := fetchReleaseAsset

	t.Cleanup(func() { fetchReleaseAsset = orig })

	fetched := 0
	fetchReleaseAsset = func(context.Context, string, string, string, ...afmpeg.ReleaseOption) ([]byte, afmpeg.Provenance, error) {
		fetched++

		return []byte("x"), afmpeg.Provenance{}, nil
	}

	for name, open := range map[string]func(cache string) string{
		"above the cache":  filepath.Dir,
		"the cache itself": func(cache string) string { return filepath.Join(cache, "afmpeg", "native-driver") },
	} {
		cache := cacheIn(t, 0o700)
		t.Setenv("XDG_CACHE_HOME", cache)

		shared := open(cache)
		if err := os.MkdirAll(shared, 0o700); err != nil {
			t.Fatal(err)
		}

		chmod(t, shared, 0o777)

		before, fetchedBefore := entries(t, cache), fetched

		_, err := NewFromRelease(t.Context(), "v1", afmpeg.VariantLGPL)
		if err == nil {
			t.Fatalf("%s: accepted by default", name)
		}

		if fetched != fetchedBefore || entries(t, cache) != before {
			t.Errorf("%s: a refusal fetched the driver or made a directory", name)
		}

		for _, want := range []string{shared, "afmpeg.WithReleaseSharedDriverCache"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q does not name %s", name, err, want)
			}
		}

		b, err := NewFromRelease(t.Context(), "v1", afmpeg.VariantLGPL, afmpeg.WithReleaseSharedDriverCache())
		if err != nil {
			t.Fatalf("%s: refused when allowed: %v", name, err)
		}

		if got, err := os.ReadFile(b.binary); err != nil || string(got) != "x" {
			t.Errorf("%s: driver holds %q, %v", name, got, err)
		}
	}
}

func entries(t *testing.T, dir string) int {
	t.Helper()

	found, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	return len(found)
}

func TestCacheDriver_ReadOnlyCacheWithAnOpenDriver(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can always write")
	}

	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	path, err := cacheDriver("drv", []byte("x"), false)
	if err != nil {
		t.Fatal(err)
	}

	chmod(t, path, 0o775)
	chmod(t, filepath.Dir(path), 0o555)
	t.Cleanup(func() { chmod(t, filepath.Dir(path), 0o755) })

	if _, err := cacheDriver("other", []byte("x"), false); err == nil ||
		strings.Contains(err.Error(), "WithReleaseSharedDriverCache") {
		t.Errorf("the option can't help when there is no copy to use, got %v", err)
	}

	_, err = cacheDriver("drv", []byte("x"), false)
	if !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), path) ||
		!strings.Contains(err.Error(), "afmpeg.WithReleaseSharedDriverCache") {
		t.Errorf("want the file, the option and the cause, got %v", err)
	}

	if _, err := cacheDriver("drv", []byte("x"), true); err != nil {
		t.Errorf("refused when allowed: %v", err)
	}
}

// A shared copy is used as it is once its bytes match, whoever owns it.
func TestCacheDriver_SharedCopy(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	path, err := cacheDriver("drv", []byte("x"), true)
	if err != nil {
		t.Fatal(err)
	}

	chmod(t, path, 0o777)

	if _, err := cacheDriver("drv", []byte("x"), true); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0o777 {
		t.Errorf("an intact copy was replaced: %v, %v", info, err)
	}

	if err := os.WriteFile(path, []byte("swapped"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := cacheDriver("drv", []byte("x"), true); err != nil {
		t.Fatal(err)
	}

	if got, err := os.ReadFile(path); err != nil || string(got) != "x" {
		t.Errorf("a changed copy was kept: %q, %v", got, err)
	}
}

func TestNotOurs_NamesTheDirectoryAndTheOption(t *testing.T) {
	t.Parallel()

	if said := notOurs("/some/dir").Error(); !strings.Contains(said, "/some/dir") ||
		!strings.Contains(said, "afmpeg.WithReleaseSharedDriverCache") {
		t.Error(said)
	}
}
