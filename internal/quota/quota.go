// Package quota bounds how much one job can write, across every file it writes.
package quota

import (
	"context"
	"math"
	"os"
	"sync"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"
)

// ErrExceeded is what a write past the budget returns.
var ErrExceeded = errors.NewSentinel("afmpeg.output_too_large",
	"afmpeg: the job wrote more than the output limit (raise it with WithOutputLimit)")

// Budget is one job's allowance. It counts how far each file is extended, so a
// seek far past the end costs what it makes a filesystem allocate, and patching
// a header costs nothing. Deleting or replacing a file gives nothing back.
type Budget struct {
	mu       sync.Mutex
	left     int64
	exceeded bool
}

// NewBudget returns a Budget of limit bytes, or nil, meaning no limit, if limit
// is not positive.
func NewBudget(limit int64) *Budget {
	if limit <= 0 {
		return nil
	}

	return &Budget{left: limit}
}

// Exceeded reports whether a write has been refused.
func (b *Budget) Exceeded() bool {
	if b == nil {
		return false
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	return b.exceeded
}

func (b *Budget) take(n int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if n > b.left {
		b.exceeded = true

		return ErrExceeded
	}

	b.left -= n

	return nil
}

type budgetKey struct{}

// WithBudget returns a context that carries b to the backend.
func WithBudget(ctx context.Context, b *Budget) context.Context {
	return context.WithValue(ctx, budgetKey{}, b)
}

// BudgetFrom returns the budget ctx carries, or nil.
func BudgetFrom(ctx context.Context) *Budget {
	b, _ := ctx.Value(budgetKey{}).(*Budget)

	return b
}

// Limit returns fs with every file written through it charged to b.
func (b *Budget) Limit(fs afero.Fs) afero.Fs {
	if b == nil {
		return fs
	}

	return &limitedFs{Fs: fs, budget: b}
}

type limitedFs struct {
	afero.Fs

	budget *Budget
}

func (l *limitedFs) Create(name string) (afero.File, error) {
	return l.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666) //nolint:mnd // what os.Create uses
}

func (l *limitedFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f, err := l.Fs.OpenFile(name, flag, perm)
	if err != nil || flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return f, err //nolint:wrapcheck // a transparent wrapper
	}

	lf := &limitedFile{File: f, budget: l.budget, appends: flag&os.O_APPEND != 0}

	if flag&os.O_TRUNC == 0 {
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()

			return nil, err //nolint:wrapcheck // a transparent wrapper
		}

		lf.end = info.Size()
	}

	return lf, nil
}

type limitedFile struct {
	afero.File

	budget  *Budget
	appends bool

	mu       sync.Mutex
	pos, end int64
}

// extend charges for writing n bytes at off. The caller holds f.mu.
func (f *limitedFile) extend(off int64, n int) error {
	if off > math.MaxInt64-int64(n) {
		return f.budget.take(math.MaxInt64)
	}

	end := off + int64(n)
	if end <= f.end {
		return nil
	}

	if err := f.budget.take(end - f.end); err != nil {
		return err
	}

	f.end = end

	return nil
}

func (f *limitedFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.appends {
		f.pos = f.end
	}

	if err := f.extend(f.pos, len(p)); err != nil {
		return 0, err
	}

	n, err := f.File.Write(p)
	f.pos += int64(n)

	return n, err //nolint:wrapcheck // a transparent wrapper
}

func (f *limitedFile) WriteString(s string) (int, error) {
	return f.Write([]byte(s))
}

func (f *limitedFile) WriteAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := f.extend(off, len(p)); err != nil {
		return 0, err
	}

	return f.File.WriteAt(p, off) //nolint:wrapcheck // a transparent wrapper
}

func (f *limitedFile) Truncate(size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := f.extend(size, 0); err != nil {
		return err
	}

	return f.File.Truncate(size) //nolint:wrapcheck // a transparent wrapper
}

func (f *limitedFile) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	n, err := f.File.Read(p)
	f.pos += int64(n)

	return n, err //nolint:wrapcheck // a transparent wrapper
}

func (f *limitedFile) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	pos, err := f.File.Seek(offset, whence)
	if err == nil {
		f.pos = pos
	}

	return pos, err //nolint:wrapcheck // a transparent wrapper
}
