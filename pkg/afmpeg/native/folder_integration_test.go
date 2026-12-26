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

// Every row of the table in spec 0048, on both backends.
func TestIntegration_JobFolder(t *testing.T) {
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

		t.Cleanup(func() { _ = rt.Close(t.Context()) })

		dir := t.TempDir()
		job, outside := filepath.Join(dir, "job"), filepath.Join(dir, "outside")

		if err := errors.Join(
			os.Mkdir(job, 0o750), os.Mkdir(outside, 0o750),
			os.WriteFile(filepath.Join(job, "in.mp4"), clip, 0o600),
			os.WriteFile(filepath.Join(outside, "secret.mp4"), clip, 0o600),
			os.Symlink("in.mp4", filepath.Join(job, "own.mp4")),
			os.Symlink("own-target.mkv", filepath.Join(job, "own.mkv")),
			os.Symlink("../outside/secret.mp4", filepath.Join(job, "out.mp4")),
			os.Symlink("../outside/new.mkv", filepath.Join(job, "out.mkv")),
			os.Symlink(filepath.Join(outside, "secret.mp4"), filepath.Join(job, "full.mp4")),
			os.Symlink(filepath.Join(outside, "new.mkv"), filepath.Join(job, "full.mkv")),
			os.Symlink("../outside", filepath.Join(job, "folder")),
		); err != nil {
			t.Fatal(err)
		}

		folder, err := afmpeg.OpenJobFolder(job)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = folder.Close() })

		run := func(in, out string) error {
			res, err := rt.RunJob(t.Context(), folder, afmpeg.Command{
				Inputs:  []afmpeg.Input{{Path: in}},
				Outputs: []afmpeg.Output{{Path: out, VideoCodec: afmpeg.CodecCopy, AudioCodec: afmpeg.CodecCopy}},
			})
			if err == nil && res.ExitCode != 0 {
				return errors.New(res.Stderr)
			}

			return err
		}

		for name, allowed := range map[string]bool{
			"in.mp4": true, "/in.mp4": true, "own.mp4": true,
			"out.mp4": false, "full.mp4": false, "folder/secret.mp4": false, "../outside/secret.mp4": false,
		} {
			_, probeErr := rt.Probe(t.Context(), folder, name)
			_, framesErr := rt.Frames(t.Context(), folder, afmpeg.FrameJob{
				Input: name, Path: "f-%d.png", Select: afmpeg.FrameSelect{Timestamps: []float64{0}},
			})

			for what, err := range map[string]error{
				"probe": probeErr, "frames": framesErr, "job": run(name, "kept.mkv"),
			} {
				checkFolderResult(t, backend, what+" reading", name, err, allowed)
			}
		}

		for name, allowed := range map[string]bool{
			"new.mkv": true, "own.mkv": true,
			"out.mkv": false, "full.mkv": false, "folder/new.mkv": false, "../outside/new.mkv": false,
		} {
			checkFolderResult(t, backend, "job writing", name, run("in.mp4", name), allowed)
		}

		if info, err := os.Stat(filepath.Join(job, "own-target.mkv")); err != nil || info.Size() == 0 {
			t.Errorf("%s: a link inside the folder should be written through: %v", backend, err)
		}

		if files, err := os.ReadDir(outside); err != nil || len(files) != 1 {
			t.Errorf("%s: outside the folder: %v, %v, want the one file", backend, files, err)
		}

		if err := folder.Close(); err != nil {
			t.Fatal(err)
		}

		if err := run("in.mp4", "closed.mkv"); !errors.Is(err, os.ErrClosed) {
			t.Errorf("%s: a job on a closed folder: %v, want ErrClosed", backend, err)
		}

		// The same link through BasePathFs is followed, as it always was.
		if _, err := rt.Probe(t.Context(), afero.NewBasePathFs(afero.NewOsFs(), job), "out.mp4"); err != nil {
			t.Errorf("%s: BasePathFs: %v", backend, err)
		}
	}
}

// An engine can finish happily without a file it was refused, so the exit code
// says nothing.
func TestIntegration_ARefusedOutputAlwaysFailsTheJob(t *testing.T) {
	driver, module := os.Getenv("AFMPEG_TEST_NATIVE_DRIVER_INTERMEDIATE"), os.Getenv("AFMPEG_TEST_FFMPEG_WASI_INTERMEDIATE")
	if driver == "" || module == "" {
		t.Skip("set AFMPEG_TEST_NATIVE_DRIVER_INTERMEDIATE and AFMPEG_TEST_FFMPEG_WASI_INTERMEDIATE to compare the backends")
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

		t.Cleanup(func() { _ = rt.Close(t.Context()) })

		for _, lead := range []string{"../outside/", "folder/", "sub/../../outside/", "/../outside/"} {
			for what, output := range map[string]afmpeg.Output{
				"playlist": {Path: lead + "q.m3u8"},
				"main playlist": {
					Path: "q.m3u8", FormatOptions: map[string]string{"master_pl_name": lead + "main.m3u8"},
				},
				"segments": {
					Path: "q.m3u8", FormatOptions: map[string]string{
						"hls_segment_filename": lead + "%d.ts", "ignore_io_errors": "1",
					},
				},
			} {
				dir := t.TempDir()
				job, outside := filepath.Join(dir, "job"), filepath.Join(dir, "outside")

				if err := errors.Join(
					os.MkdirAll(filepath.Join(job, "sub"), 0o750), os.Mkdir(outside, 0o750),
					os.WriteFile(filepath.Join(job, "in.mp4"), clip, 0o600),
					os.Symlink("../outside", filepath.Join(job, "folder")),
				); err != nil {
					t.Fatal(err)
				}

				folder, err := afmpeg.OpenJobFolder(job)
				if err != nil {
					t.Fatal(err)
				}

				t.Cleanup(func() { _ = folder.Close() })

				output.Format, output.VideoCodec = "hls", afmpeg.CodecCopy

				res, err := rt.RunJob(t.Context(), folder, afmpeg.Command{
					Inputs: []afmpeg.Input{{Path: "in.mp4"}}, Outputs: []afmpeg.Output{output},
				})
				if !errors.Is(err, afmpeg.ErrOutsideJobFolder) {
					t.Errorf("%s: %s under %s: exit %d, %v, want ErrOutsideJobFolder\n%s",
						backend, what, lead, res.ExitCode, err, res.Stderr)
				}

				if files, err := os.ReadDir(outside); err != nil || len(files) != 0 {
					t.Errorf("%s: %s under %s: outside the folder: %v, %v", backend, what, lead, files, err)
				}
			}
		}
	}
}

// An image sequence ends at the first image the engine can't find.
func TestIntegration_AJobCanDoWithoutARefusedFile(t *testing.T) {
	driver, module := os.Getenv("AFMPEG_TEST_NATIVE_DRIVER"), os.Getenv("AFMPEG_TEST_FFMPEG_WASI")
	if driver == "" || module == "" {
		t.Skip("set AFMPEG_TEST_NATIVE_DRIVER and AFMPEG_TEST_FFMPEG_WASI to compare the backends")
	}

	clip := synthClip(t)

	for backend, opt := range map[string]afmpeg.Option{
		"native": afmpeg.WithBackend(native.New(native.WithNativeBinary(driver))),
		"wasm":   afmpeg.WithModuleFile(module),
	} {
		dir := t.TempDir()
		job := filepath.Join(dir, "job")

		if err := errors.Join(os.Mkdir(job, 0o750), os.WriteFile(filepath.Join(job, "in.mp4"), clip, 0o600)); err != nil {
			t.Fatal(err)
		}

		folder, err := afmpeg.OpenJobFolder(job)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = folder.Close() })

		rt, err := afmpeg.New(t.Context(), opt)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = rt.Close(t.Context()) })

		if _, err := rt.Frames(t.Context(), folder, afmpeg.FrameJob{
			Input: "in.mp4", Path: "%d.png", Select: afmpeg.FrameSelect{Timestamps: []float64{0, 0.1, 0.2}},
		}); err != nil {
			t.Fatal(err)
		}

		size := func() int64 {
			res, err := rt.RunJob(t.Context(), folder, afmpeg.Command{
				Inputs:  []afmpeg.Input{{Path: "%d.png", Format: "image2"}},
				Outputs: []afmpeg.Output{{Path: "out.mkv", VideoCodec: afmpeg.CodecCopy}},
			})
			if err != nil || res.ExitCode != 0 {
				t.Fatalf("%s: exit %d, %v: %s", backend, res.ExitCode, err, res.Stderr)
			}

			info, err := folder.Stat("out.mkv")
			if err != nil {
				t.Fatal(err)
			}

			return info.Size()
		}

		all, last := size(), filepath.Join(job, "2.png")

		if err := errors.Join(os.Rename(last, filepath.Join(dir, "2.png")), os.Symlink("../2.png", last)); err != nil {
			t.Fatal(err)
		}

		refused := size()

		if err := os.Remove(last); err != nil {
			t.Fatal(err)
		}

		if missing := size(); refused != missing || refused >= all {
			t.Errorf("%s: wrote %d bytes, %d with the last image refused and %d with it missing",
				backend, all, refused, missing)
		}
	}
}

func checkFolderResult(t *testing.T, backend, what, name string, err error, allowed bool) {
	t.Helper()

	switch {
	case allowed && err != nil:
		t.Errorf("%s: %s %q: %v", backend, what, name, err)
	case !allowed && err == nil:
		t.Errorf("%s: %s %q: it worked", backend, what, name)
	case !allowed && !errors.Is(err, afmpeg.ErrOutsideJobFolder):
		t.Errorf("%s: %s %q: %v, want ErrOutsideJobFolder", backend, what, name, err)
	case !allowed && !strings.Contains(err.Error(), name):
		t.Errorf("%s: %s %q: %v doesn't name it", backend, what, name, err)
	}
}
