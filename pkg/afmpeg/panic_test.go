package afmpeg_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

// panicFs panics in the one operation it names.
type panicFs struct {
	afero.Fs

	in string
}

func (f panicFs) Stat(name string) (os.FileInfo, error) {
	if f.in == "stat" {
		panic("disk on fire")
	}

	return f.Fs.Stat(name)
}

func (f panicFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	file, err := f.Fs.OpenFile(name, flag, perm)
	if err != nil || f.in != "close" {
		return file, err
	}

	return panicFile{file}, nil
}

type panicFile struct{ afero.File }

func (panicFile) Close() error { panic("disk on fire") }

func TestRun_aPanickingFilesystemFailsTheJob(t *testing.T) {
	t.Parallel()

	rt, err := afmpeg.New(t.Context(), afmpeg.WithModuleBytes(guestModule))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rt.Close(context.Background()) }()

	fs := afero.NewMemMapFs()
	if err := afero.WriteFile(fs, "in", []byte("SOURCE"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := afmpeg.WithProgress(t.Context(), make(chan afmpeg.Progress, 1))

	for in, args := range map[string][]string{
		"stat":  {`{"op":"process","inputs":[{"path":"in"}]}`},
		"close": {"copy", "in", "out"},
	} {
		if _, err := rt.Run(ctx, panicFs{fs, in}, args...); err == nil || !strings.Contains(err.Error(), "disk on fire") {
			t.Errorf("%s: err = %v, want the panic", in, err)
		}

		if res, err := rt.Run(ctx, fs, "copy", "in", "out"); err != nil || res.ExitCode != 0 {
			t.Errorf("%s: the next job: %+v, %v", in, res, err)
		}
	}
}
