package afmpeg_test

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

func TestOutputLimits(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	rt, err := afmpeg.New(ctx, afmpeg.WithModuleBytes(guestModule),
		afmpeg.WithLogLimit(10), afmpeg.WithResultLimit(5))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rt.Close(ctx) }()

	res, err := rt.Run(ctx, afero.NewMemMapFs(), "stderr:start"+strings.Repeat(".", 1000)+"stop!")
	if err != nil || !strings.HasPrefix(res.Stderr, "start\n[afmpeg: ") || !strings.Contains(res.Stderr, "top!") {
		t.Errorf("log %q, %v; want its start, a marker and its end", res.Stderr, err)
	}

	if _, err := rt.Run(ctx, afero.NewMemMapFs(), "stdout:123456"); !errors.Is(err, afmpeg.ErrResultTooLarge) {
		t.Errorf("err = %v, want ErrResultTooLarge", err)
	}

	if res, err := rt.Run(ctx, afero.NewMemMapFs(), "stdout:1234"); err != nil || !strings.HasPrefix(res.Stdout, "1234") {
		t.Errorf("a result inside the limit: %q, %v", res.Stdout, err)
	}
}

// The limit holds for the guest's private /tmp as well as for the caller's files.
func TestOutputLimitOnTheWebAssemblyBackend(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	rt, err := afmpeg.New(ctx, afmpeg.WithModuleBytes(guestModule), afmpeg.WithOutputLimit(10))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rt.Close(ctx) }()

	for _, out := range []string{"out.bin", "/tmp/out.bin"} {
		for size, want := range map[int]error{10: nil, 11: afmpeg.ErrOutputTooLarge} {
			fs := afero.NewMemMapFs()
			if err := afero.WriteFile(fs, "in.bin", make([]byte, size), 0o600); err != nil {
				t.Fatal(err)
			}

			if _, err := rt.Run(ctx, fs, "copy", "in.bin", out); !errors.Is(err, want) {
				t.Errorf("%d bytes to %s: err = %v, want %v", size, out, err, want)
			}
		}
	}
}

// writesOneByteAt writes a byte so that the file ends at size.
type writesOneByteAt struct{ size int64 }

func (w writesOneByteAt) Invoke(_ context.Context, fs afero.Fs, _ ...string) (afmpeg.Result, error) {
	f, err := fs.Create("out")
	if err != nil {
		return afmpeg.Result{}, err
	}

	_, err = f.WriteAt([]byte{1}, w.size-1)

	return afmpeg.Result{}, errors.Join(err, f.Close())
}

func (writesOneByteAt) Close(context.Context) error { return nil }

func TestTheDefaultOutputLimitIs64GiB(t *testing.T) {
	t.Parallel()

	for size, want := range map[int64]error{64 << 30: nil, 64<<30 + 1: afmpeg.ErrOutputTooLarge} {
		rt, err := afmpeg.New(context.Background(), afmpeg.WithBackend(&skipsPreflight{Backend: writesOneByteAt{size}}))
		if err != nil {
			t.Fatal(err)
		}

		// A real file, because it can be sparse.
		fs := afero.NewBasePathFs(afero.NewOsFs(), t.TempDir())
		if _, err := rt.Run(context.Background(), fs, "job"); !errors.Is(err, want) {
			t.Errorf("a file of %d bytes: err = %v, want %v", size, err, want)
		}
	}
}

// skipsPreflight answers the vocabulary check New makes, so that Backend sees
// only the job.
type skipsPreflight struct {
	afmpeg.Backend

	asked bool
}

func (s *skipsPreflight) Invoke(ctx context.Context, fs afero.Fs, args ...string) (afmpeg.Result, error) {
	if !s.asked {
		s.asked = true

		return afmpeg.Result{}, nil
	}

	return s.Backend.Invoke(ctx, fs, args...)
}
