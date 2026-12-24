package quota

import (
	"context"
	"io"
	"math"
	"os"
	"testing"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"
)

func open(t *testing.T, fs afero.Fs, name string, flag int) afero.File {
	t.Helper()

	f, err := fs.OpenFile(name, flag, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return f
}

const create = os.O_RDWR | os.O_CREATE | os.O_TRUNC

// Each case writes up to the budget of 10 and then one byte over.
func TestBudgetCountsHowFarFilesGrow(t *testing.T) {
	t.Parallel()

	for name, spend := range map[string]func(fs afero.Fs) error{
		"across files": func(fs afero.Fs) error {
			for _, n := range []string{"a", "b"} {
				if _, err := open(t, fs, n, create).WriteString("12345"); err != nil {
					return err
				}
			}

			return nil
		},
		"patching what is already there is free": func(fs afero.Fs) error {
			f := open(t, fs, "a", create)
			_, _ = f.Write([]byte("1234567890"))
			_, _ = f.Seek(2, io.SeekStart)
			_, _ = f.Read(make([]byte, 1))

			if _, err := f.Write([]byte("1234567")); err != nil {
				return err
			}

			_, err := f.WriteAt([]byte("12"), 0)

			return err
		},
		"a gap costs its length": func(fs afero.Fs) error {
			f := open(t, fs, "a", create)
			_, _ = f.Seek(9, io.SeekStart)
			_, err := f.Write([]byte("1"))

			return err
		},
		"growing by truncate": func(fs afero.Fs) error { return open(t, fs, "a", create).Truncate(10) },
		"overwriting an existing file is free": func(fs afero.Fs) error {
			if _, err := open(t, fs, "old", os.O_RDWR).Write([]byte("overwritten")); err != nil {
				return err
			}

			_, err := open(t, fs, "a", create).Write([]byte("1234567890"))

			return err
		},
		"appending": func(fs afero.Fs) error {
			_, err := open(t, fs, "old", os.O_WRONLY|os.O_APPEND).Write([]byte("1234567890"))

			return err
		},
	} {
		budget := NewBudget(10)
		root := afero.NewMemMapFs()

		if err := afero.WriteFile(root, "old", []byte("not charged"), 0o600); err != nil {
			t.Fatal(err)
		}

		fs := budget.Limit(root)
		if err := spend(fs); err != nil || budget.Exceeded() {
			t.Errorf("%s: %v, exceeded %v; want it to fit", name, err, budget.Exceeded())
		}

		if _, err := open(t, fs, "last", create).Write([]byte("1")); !errors.Is(err, ErrExceeded) || !budget.Exceeded() {
			t.Errorf("%s: one more byte: %v, want ErrExceeded", name, err)
		}
	}
}

func TestBudgetRefusesAWriteAtTheEndOfTheNumberLine(t *testing.T) {
	t.Parallel()

	f := open(t, NewBudget(10).Limit(afero.NewMemMapFs()), "a", create)
	if _, err := f.WriteAt([]byte("12"), math.MaxInt64); !errors.Is(err, ErrExceeded) {
		t.Errorf("err = %v, want ErrExceeded", err)
	}
}

func TestNoBudgetChangesNothing(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	if b := NewBudget(0); b.Limit(fs) != fs || b.Exceeded() || BudgetFrom(context.Background()) != nil {
		t.Error("a missing budget limits something")
	}

	b := NewBudget(1)
	if BudgetFrom(WithBudget(context.Background(), b)) != b {
		t.Error("the context does not carry the budget")
	}
}
