//go:build unix

package atomicfile_test

import (
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/internal/atomicfile"
)

// The size limit is the whole process's, so this can't run beside other tests.
func TestWrite_keepsTheOldFileWhenTheNewOneIsCutShort(t *testing.T) { //nolint:paralleltest // see above
	dir := t.TempDir()
	path := filepath.Join(dir, "f")

	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := withFilesCutAtFourBytes(t, func() error {
		return atomicfile.Write(path, []byte("too long"), 0o600)
	})
	if !errors.Is(err, syscall.EFBIG) {
		t.Errorf("err = %v, want the write's own error", err)
	}

	if got, err := os.ReadFile(path); err != nil || string(got) != "old" { //nolint:gosec // a test path
		t.Errorf("read %q, %v, want the old file", got, err)
	}

	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("left %v behind, %v", entries, err)
	}
}

func withFilesCutAtFourBytes(t *testing.T, do func() error) error {
	t.Helper()

	var before syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &before); err != nil {
		t.Fatal(err)
	}

	limit := before
	limit.Cur = 4

	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)

	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}

	err := do()

	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &before); err != nil {
		t.Fatal(err)
	}

	return err
}
