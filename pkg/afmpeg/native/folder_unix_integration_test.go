//go:build unix

package native_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg/native"
)

// A pipe that nothing writes to would hold the job, and every job behind it.
func TestIntegration_JobFolderRefusesAPipe(t *testing.T) {
	driver, module := os.Getenv("AFMPEG_TEST_NATIVE_DRIVER"), os.Getenv("AFMPEG_TEST_FFMPEG_WASI")
	if driver == "" || module == "" {
		t.Skip("set AFMPEG_TEST_NATIVE_DRIVER and AFMPEG_TEST_FFMPEG_WASI to compare the backends")
	}

	clip := synthClip(t)

	for backend, opt := range map[string]afmpeg.Option{
		"native": afmpeg.WithBackend(native.New(native.WithNativeBinary(driver))),
		"wasm":   afmpeg.WithModuleFile(module),
	} {
		rt, err := afmpeg.New(t.Context(), opt)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = rt.Close(context.Background()) })

		job := t.TempDir()

		if err := errors.Join(
			os.WriteFile(filepath.Join(job, "in.mp4"), clip, 0o600),
			syscall.Mkfifo(filepath.Join(job, "pipe.mp4"), 0o600),
			syscall.Mkfifo(filepath.Join(job, "pipe.mkv"), 0o600),
		); err != nil {
			t.Fatal(err)
		}

		folder, err := afmpeg.OpenJobFolder(job)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = folder.Close() })

		run := func(in, out string) error {
			_, err := rt.RunJob(t.Context(), folder, afmpeg.Command{
				Inputs:  []afmpeg.Input{{Path: in}},
				Outputs: []afmpeg.Output{{Path: out, VideoCodec: afmpeg.CodecCopy, AudioCodec: afmpeg.CodecCopy}},
			})

			return err
		}

		for _, call := range []struct {
			what, name string
			do         func() error
		}{
			{"probe", "pipe.mp4", func() error { _, err := rt.Probe(t.Context(), folder, "pipe.mp4"); return err }}, //nolint:nlreturn // one line
			{"job reading", "pipe.mp4", func() error { return run("pipe.mp4", "out.mkv") }},
			{"job writing", "pipe.mkv", func() error { return run("in.mp4", "pipe.mkv") }},
		} {
			done := make(chan error, 1)
			go func() { done <- call.do() }()

			select {
			case err := <-done:
				if !errors.Is(err, afmpeg.ErrNotRegularFile) || !strings.Contains(err.Error(), call.name) {
					t.Errorf("%s: %s: %v, want ErrNotRegularFile naming %s", backend, call.what, err, call.name)
				}
			case <-time.After(30 * time.Second):
				t.Fatalf("%s: %s is still waiting", backend, call.what)
			}
		}

		if err := run("in.mp4", "after.mkv"); err != nil {
			t.Errorf("%s: a job after the refusals: %v", backend, err)
		}
	}
}
