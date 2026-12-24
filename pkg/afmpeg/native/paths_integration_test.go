package native_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg/native"
)

// The two backends treat some paths differently, and guest-filesystem.md says how.
func TestIntegration_PathsBehaveAsDocumented(t *testing.T) {
	driver, module := os.Getenv("AFMPEG_TEST_NATIVE_DRIVER"), os.Getenv("AFMPEG_TEST_FFMPEG_WASI")
	if driver == "" || module == "" {
		t.Skip("set AFMPEG_TEST_NATIVE_DRIVER and AFMPEG_TEST_FFMPEG_WASI to compare the backends")
	}

	clip := synthClip(t)

	// Not t.TempDir, which can be under /tmp.
	dir, err := os.MkdirTemp(".", "paths-")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	if err := os.Mkdir(filepath.Join(dir, "job"), 0o750); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"secret.mp4", "job/in.mp4"} {
		if err := os.WriteFile(filepath.Join(dir, name), clip, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}

	// On WebAssembly, /tmp is the job's own.
	underTmp := strings.HasPrefix(abs, "/tmp/")

	above := "../" + filepath.Base(filepath.Dir(abs)) + "/" + dir + "/secret.mp4"
	disk, slash := afero.NewOsFs(), afero.NewBasePathFs(afero.NewOsFs(), "/")
	job := afero.NewBasePathFs(afero.NewOsFs(), filepath.Join(dir, "job"))

	for _, backend := range []string{"native", "wasm"} {
		opt := afmpeg.WithModuleFile(module)
		if backend == "native" {
			opt = afmpeg.WithBackend(native.New(native.WithNativeBinary(driver)))
		}

		rt, err := afmpeg.New(t.Context(), opt)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = rt.Close(t.Context()) })

		for _, tt := range []struct {
			what, path   string
			fs           afero.Fs
			native, wasm bool
		}{
			{"the whole disk, a full path", filepath.Join(abs, "secret.mp4"), disk, true, false},
			{"the whole disk, above the working directory", above, disk, true, false},
			{"rooted at /, a full path", filepath.Join(abs, "secret.mp4"), slash, true, !underTmp},
			{"a job folder, its own file", "in.mp4", job, true, true},
			{"a job folder, its own file from the root", "/in.mp4", job, true, true},
			{"a job folder, above it", "../secret.mp4", job, false, false},
			{"a job folder, a full path outside it", filepath.Join(abs, "secret.mp4"), job, false, false},
		} {
			want := tt.wasm
			if backend == "native" {
				want = tt.native
			}

			res, err := rt.Probe(t.Context(), tt.fs, tt.path)
			if got := err == nil && len(res.Streams) > 0; got != want {
				t.Errorf("%s: %s: read %v, want %v (%v)", backend, tt.what, got, want, err)
			}
		}

		mem := afero.NewMemMapFs()
		if err := afero.WriteFile(mem, "in.mp4", clip, 0o600); err != nil {
			t.Fatal(err)
		}

		_, err = rt.RunJob(t.Context(), mem, afmpeg.Command{
			Inputs:  []afmpeg.Input{{Path: "in.mp4"}},
			Outputs: []afmpeg.Output{{Path: "/tmp/o.mkv", VideoCodec: "copy", AudioCodec: "copy"}},
		})

		kept, _ := afero.Exists(mem, "/tmp/o.mkv")
		if backend == "native" && (err != nil || !kept) {
			t.Errorf("native: an output under /tmp: kept %v, %v", kept, err)
		}

		if backend == "wasm" && !errors.Is(err, afmpeg.ErrScratchOutput) {
			t.Errorf("wasm: an output under /tmp: %v, want ErrScratchOutput", err)
		}
	}
}
