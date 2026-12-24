// Package atomicfile writes files that other goroutines and processes may be
// reading or executing.
package atomicfile

import (
	"os"
	"path/filepath"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

// Write puts data at path in one step: nobody sees a partial file, and an
// executable can be run as soon as Write returns.
func Write(path string, data []byte, perm os.FileMode) error {
	tmp, err := writeTemp(filepath.Dir(path), data, perm)
	if err != nil {
		return err
	}

	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)

		return errors.WithStack(err)
	}

	return nil
}

func writeTemp(dir string, data []byte, perm os.FileMode) (string, error) {
	// A child forked while the file is open for writing inherits it, and running
	// the file then fails with ETXTBSY until that child execs (golang/go#22315).
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", errors.WithStack(err)
	}

	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(perm), f.Close()); err != nil {
		_ = os.Remove(f.Name())

		return "", errors.WithStack(err)
	}

	return f.Name(), nil
}
