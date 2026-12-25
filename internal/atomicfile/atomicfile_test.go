package atomicfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/internal/atomicfile"
)

func TestWrite_replacesAndSetsTheMode(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("a longer, older file"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := atomicfile.Write(path, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path) //nolint:gosec // a test path
	if err != nil || string(got) != "new" {
		t.Fatalf("read %q, %v", got, err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode %v, want 0755", info.Mode().Perm())
	}
}

func TestWrite_leavesNothingBehindWhenItFails(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// A directory cannot be replaced by a file.
	path := filepath.Join(dir, "taken")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := atomicfile.Write(path, []byte("x"), 0o600); err == nil {
		t.Fatal("no error")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Errorf("left %v behind", entries)
	}
}

func TestWrite_reportsAMissingDirectory(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "missing", "f")

	if err := atomicfile.Write(path, []byte("x"), 0o600); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want it to say the directory is missing", err)
	}
}
