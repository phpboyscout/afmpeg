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

	mine := t.TempDir()
	me := ownedBySomeone(t, mine)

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

	ownedBySomeone(t, link)

	if err := checkPrivate(link, me); err != nil {
		t.Errorf("our own link to a directory that root owns: %v", err)
	}

	if err := checkPrivate(link, me+1); err == nil {
		t.Error("another user's link to a trusted directory was accepted")
	}
}

// ownedBySomeone returns the user who owns name, who is never root. Root, as in CI,
// gives it to somebody else, so that these tests mean the same there.
func ownedBySomeone(t *testing.T, name string) int {
	t.Helper()

	if me := os.Geteuid(); me != 0 {
		return me
	}

	const someone = 1000

	if err := os.Lchown(name, someone, someone); err != nil {
		t.Fatal(err)
	}

	return someone
}

func TestTrustedOwner(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		owner uint32
		uid   int
		want  bool
	}{
		{1000, 1000, true},
		{0, 1000, true},
		{0, 0, true},
		{1001, 1000, false},
		{1000, 0, false},
	} {
		if got := trustedOwner(&syscall.Stat_t{Uid: tc.owner}, tc.uid); got != tc.want {
			t.Errorf("owned by %d, user %d: %v, want %v", tc.owner, tc.uid, got, tc.want)
		}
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
		"open to its group":        {0o775, os.Getegid() == os.Geteuid()},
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

			if _, err := cacheDriver("drv", []byte("x"), true); err != nil {
				t.Errorf("%s: refused when allowed: %v", name, err)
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

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink("/usr", link); err != nil {
		t.Fatal(err)
	}

	me := ownedBySomeone(t, link)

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

func TestCacheDriver_RefusesADirectoryOthersCanWrite(t *testing.T) {
	for _, shared := range []string{"afmpeg", "afmpeg/native-driver"} {
		base := t.TempDir()
		t.Setenv("XDG_CACHE_HOME", base)

		if _, err := cacheDriver("drv", []byte("x"), false); err != nil {
			t.Fatalf("a private cache: %v", err)
		}

		chmod(t, filepath.Join(base, shared), 0o777)

		if _, err := cacheDriver("drv", []byte("x"), false); err == nil {
			t.Errorf("%s is open to everyone and was accepted", shared)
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

	if _, err := cacheDriver("drv", []byte("x"), true); err != nil {
		t.Errorf("refused when allowed: %v", err)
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

	if _, err := cacheDriver("drv", []byte("x"), true); err != nil {
		t.Errorf("refused when allowed: %v", err)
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

	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	me := ownedBySomeone(t, path)

	if !ownFile(path, me) || ownFile(path, me+1) {
		t.Error("want our own file trusted and another user's not")
	}

	private := filepath.Join(t.TempDir(), "d")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}

	ownedBySomeone(t, private)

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
