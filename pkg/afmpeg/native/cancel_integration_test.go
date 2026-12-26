package native_test

import (
	"context"
	"maps"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg/native"
)

// eventFs calls hit before each file operation a job makes.
type eventFs struct {
	afero.Fs

	hit func()
}

type eventFile struct {
	afero.File

	hit func()
}

func (f eventFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f.hit()

	file, err := f.Fs.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}

	return eventFile{file, f.hit}, nil
}

func (f eventFs) Open(name string) (afero.File, error) { return f.OpenFile(name, os.O_RDONLY, 0) }

func (f eventFs) Create(name string) (afero.File, error) {
	return f.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
}

func (f eventFile) Read(b []byte) (int, error) { f.hit(); return f.File.Read(b) }

func (f eventFile) ReadAt(b []byte, off int64) (int, error) { f.hit(); return f.File.ReadAt(b, off) }

func (f eventFile) Write(b []byte) (int, error) { f.hit(); return f.File.Write(b) }

func (f eventFile) WriteAt(b []byte, off int64) (int, error) { f.hit(); return f.File.WriteAt(b, off) }

func (f eventFile) Seek(off int64, whence int) (int64, error) {
	f.hit()

	return f.File.Seek(off, whence)
}

func (f eventFile) Close() error { f.hit(); return f.File.Close() }

// written returns every file a job left in fs, by name.
func written(t *testing.T, fs afero.Fs) map[string]string {
	t.Helper()

	files := map[string]string{}

	if err := afero.Walk(fs, ".", func(name string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || name == "in.mp4" {
			return err
		}

		body, err := afero.ReadFile(fs, name)
		files[name] = string(body)

		return err
	}); err != nil {
		t.Fatal(err)
	}

	return files
}

// A job cancelled at any point ends promptly and leaves no goroutine or temporary
// file behind, and one that still succeeds has written everything. Not parallel:
// it counts goroutines and files.
func TestIntegration_CancelledAtEveryFileEvent(t *testing.T) {
	driver := integrationDriver(t, afmpeg.ProfileIntermediate, false) // the lean engine can't write HLS

	module := os.Getenv("AFMPEG_TEST_FFMPEG_WASI_INTERMEDIATE")
	if module == "" {
		t.Skip("set AFMPEG_TEST_FFMPEG_WASI_INTERMEDIATE to cancel jobs on both backends")
	}

	clip := synthClip(t)

	// t.TempDir would put this test's name in the socket's path, which macOS limits
	// to 104 bytes.
	tmp, err := os.MkdirTemp("", "at")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)

	for name, opt := range map[string]afmpeg.Option{
		"native": afmpeg.WithBackend(native.New(native.WithNativeBinary(driver))),
		"wasm":   afmpeg.WithModuleFile(module),
	} {
		rt, err := afmpeg.New(t.Context(), opt)
		if err != nil {
			t.Fatal(err)
		}

		jobs := map[string]afmpeg.Output{
			"mp4": {Path: "out.mp4", Map: []string{"0:v", "0:a"}, VideoCodec: afmpeg.CodecCopy, AudioCodec: afmpeg.CodecCopy},
			"hls": {
				Path: "out.m3u8", Map: []string{"0:v"}, VideoCodec: afmpeg.CodecCopy,
				FormatOptions: map[string]string{"hls_time": "0.2"},
			},
		}

		// run cancels the job at its at-th file event. It returns how many there
		// were, and what the job wrote.
		run := func(job string, at int64) (int64, map[string]string, error) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			mem := afero.NewMemMapFs()
			if err := afero.WriteFile(mem, "in.mp4", clip, 0o600); err != nil {
				t.Fatal(err)
			}

			var events atomic.Int64

			res, err := rt.RunJob(ctx, eventFs{mem, func() {
				if events.Add(1) == at {
					cancel()
				}
			}}, afmpeg.Command{
				Inputs:  []afmpeg.Input{{Path: "in.mp4"}},
				Outputs: []afmpeg.Output{jobs[job]},
			})

			if err == nil && res.ExitCode != 0 {
				err = errors.Newf("exit code %d and no error: %s", res.ExitCode, res.Stderr)
			}

			return events.Load(), written(t, mem), err
		}

		before := 0

		for job := range jobs {
			total, whole, err := run(job, 0)
			if err != nil {
				t.Fatalf("%s %s: the job fails without being cancelled: %v", name, job, err)
			}

			if whole[jobs[job].Path] == "" {
				t.Fatalf("%s %s: the job wrote no %s", name, job, jobs[job].Path)
			}

			before = max(before, runtime.NumGoroutine())

			for at := int64(1); at <= total; at++ {
				began := time.Now()

				// A cancel can lose the race with a job that is nearly done.
				_, got, err := run(job, at)
				if err != nil && !errors.Is(err, context.Canceled) {
					t.Errorf("%s %s: cancelled at event %d of %d: %v", name, job, at, total, err)
				}

				if err == nil && !maps.Equal(got, whole) {
					t.Errorf("%s %s: cancelled at event %d of %d: succeeded with incomplete output", name, job, at, total)
				}

				if took := time.Since(began); took > 10*time.Second {
					t.Errorf("%s %s: cancelled at event %d of %d: took %v", name, job, at, total, took)
				}
			}
		}

		for wait := 0; runtime.NumGoroutine() > before && wait < 100; wait++ {
			time.Sleep(10 * time.Millisecond)
		}

		if now := runtime.NumGoroutine(); now > before {
			t.Errorf("%s: %d goroutines before, %d after", name, before, now)
		}

		if err := rt.Close(t.Context()); err != nil {
			t.Error(err)
		}

		left, err := os.ReadDir(tmp)
		if err != nil {
			t.Fatal(err)
		}

		for _, entry := range left {
			t.Errorf("%s: left %s in the temporary directory", name, entry.Name())
		}
	}
}
