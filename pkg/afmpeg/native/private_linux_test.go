package native

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"gitlab.com/phpboyscout/go/errors"
)

// withoutRootsAccess makes root, as in CI, obey file modes until the test ends. The
// kernel sets this for one thread, so the test keeps to its own.
func withoutRootsAccess(t *testing.T) {
	t.Helper()

	if os.Geteuid() != 0 {
		return
	}

	const someone = 1000

	runtime.LockOSThread()

	if err := syscall.Setfsuid(someone); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := syscall.Setfsuid(0); err != nil {
			t.Error(err)

			return
		}

		runtime.UnlockOSThread()
	})
}

func TestCacheDriver_ReadOnlyCacheWithAnOpenDriver(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", base)
	chmod(t, filepath.Dir(base), 0o755)

	path, err := cacheDriver("drv", []byte("x"), false)
	if err != nil {
		t.Fatal(err)
	}

	chmod(t, path, 0o775)
	chmod(t, filepath.Dir(path), 0o555)
	t.Cleanup(func() { chmod(t, filepath.Dir(path), 0o755) })
	withoutRootsAccess(t)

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
