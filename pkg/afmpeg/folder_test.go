package afmpeg_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/internal/vfs"
	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"

	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"
)

// folderEngine stands in for an engine that does what the test says with the job's files.
type folderEngine func(ctx context.Context, fs afero.Fs) (afmpeg.Result, error)

func (e folderEngine) Invoke(ctx context.Context, fs afero.Fs, _ ...string) (afmpeg.Result, error) {
	return e(ctx, fs)
}

func (folderEngine) Close(context.Context) error { return nil }

func folderRuntime(t *testing.T, e folderEngine) *afmpeg.Runtime {
	t.Helper()

	rt, err := afmpeg.New(t.Context(), afmpeg.WithBackend(&skipsPreflight{Backend: e}),
		afmpeg.WithOutputLimit(0)) // the limit turns every Create into an OpenFile
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = rt.Close(context.Background()) })

	return rt
}

const outsideText = "from outside"

// newJobFolder makes a job folder with a link of each kind beside a folder of
// files that no job may touch.
func newJobFolder(t *testing.T) (folder *afmpeg.JobFolder, job, outside string) {
	t.Helper()

	dir := t.TempDir()
	job, outside = filepath.Join(dir, "job"), filepath.Join(dir, "outside")

	if err := errors.Join(
		os.MkdirAll(filepath.Join(job, "sub"), 0o750),
		os.Mkdir(outside, 0o750),
		os.WriteFile(filepath.Join(job, "in.mp4"), []byte("inside"), 0o600),
		os.WriteFile(filepath.Join(outside, "secret.mp4"), []byte(outsideText), 0o600),
		os.Symlink("in.mp4", filepath.Join(job, "own.mp4")),
		os.Symlink("../in.mp4", filepath.Join(job, "sub", "own.mp4")),
		os.Symlink("../outside/secret.mp4", filepath.Join(job, "out.mp4")),
		os.Symlink("../outside/new.mp4", filepath.Join(job, "new.mp4")),
		os.Symlink(filepath.Join(outside, "secret.mp4"), filepath.Join(job, "full.mp4")),
		os.Symlink(filepath.Join(job, "in.mp4"), filepath.Join(job, "full-own.mp4")),
		os.Symlink("../outside", filepath.Join(job, "folder")),
	); err != nil {
		t.Fatal(err)
	}

	folder, err := afmpeg.OpenJobFolder(job)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = folder.Close() })

	return folder, job, outside
}

var folderNames = map[string]bool{ // whether a job may use it
	"in.mp4": true, "/in.mp4": true, "sub/../in.mp4": true, "missing/../in.mp4": true, "own.mp4": true, "sub/own.mp4": true,
	"out.mp4": false, "/out.mp4": false, "new.mp4": false, "full.mp4": false, "full-own.mp4": false,
	"folder/secret.mp4": false, "folder/new.mp4": false, "../outside/secret.mp4": false, "/../outside/secret.mp4": false,
}

// outsideUnchanged checks that nothing was written or created outside the folder.
func outsideUnchanged(t *testing.T, outside string) {
	t.Helper()

	files, err := os.ReadDir(outside)
	if err != nil || len(files) != 1 {
		t.Errorf("outside the folder: %v, %v, want the one file", files, err)
	}

	if got, err := os.ReadFile(filepath.Join(outside, "secret.mp4")); err != nil || string(got) != outsideText {
		t.Errorf("the file outside holds %q, %v", got, err)
	}
}

func refusedAs(t *testing.T, err error, name string) {
	t.Helper()

	if !errors.Is(err, afmpeg.ErrOutsideJobFolder) {
		t.Fatalf("%q: %v, want ErrOutsideJobFolder", name, err)
	}

	if !strings.Contains(err.Error(), `"`+name+`"`) {
		t.Errorf("%v doesn't name %q", err, name)
	}

	if name != "../outside/secret.mp4" && name != "/../outside/secret.mp4" && strings.Contains(err.Error(), "outside/") {
		t.Errorf("%v says where the link leads", err)
	}
}

func TestJobFolder_reading(t *testing.T) {
	t.Parallel()

	folder, _, outside := newJobFolder(t)

	for name, allowed := range folderNames {
		for _, needed := range []bool{true, false} {
			rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
				got, err := afero.ReadFile(fs, name)
				if allowed && (err != nil || string(got) != "inside") {
					t.Errorf("%q: read %q, %v", name, got, err)
				}

				if !allowed && err == nil {
					t.Errorf("%q: read %q", name, got)
				}

				if err != nil && needed {
					return afmpeg.Result{ExitCode: 1, Stderr: "no input"}, nil
				}

				return afmpeg.Result{}, nil
			})

			res, err := rt.Run(t.Context(), folder)

			switch {
			case allowed || !needed:
				if err != nil {
					t.Errorf("%q, needed %v: %v", name, needed, err)
				}
			default:
				refusedAs(t, err, name)

				if res.Stderr != "no input" {
					t.Errorf("%q: the engine's own message is lost: %+v", name, res)
				}
			}
		}
	}

	outsideUnchanged(t, outside)
}

// The engine here always reports success, so only the refusal can fail the job.
func TestJobFolder_writing(t *testing.T) {
	t.Parallel()

	for name, allowed := range folderNames {
		for how, write := range map[string]func(afero.Fs) error{
			"open": func(fs afero.Fs) error {
				f, err := fs.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
				if err != nil {
					return err
				}

				return f.Close()
			},
			"create": func(fs afero.Fs) error {
				f, err := fs.Create(name)
				if err != nil {
					return err
				}

				return f.Close()
			},
		} {
			folder, _, outside := newJobFolder(t)

			var wrote error

			rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
				wrote = write(fs)

				return afmpeg.Result{}, nil
			})

			_, err := rt.Run(t.Context(), folder)

			if allowed && (err != nil || wrote != nil) {
				t.Errorf("%s %q: %v, %v", how, name, err, wrote)
			}

			if !allowed {
				refusedAs(t, err, name)
			}

			outsideUnchanged(t, outside)
		}
	}
}

func TestJobFolder_renaming(t *testing.T) {
	t.Parallel()

	folder, job, outside := newJobFolder(t)

	rename := func(from, to string) error {
		rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
			_ = fs.Rename(from, to)

			return afmpeg.Result{}, nil
		})

		_, err := rt.Run(t.Context(), folder)

		return err
	}

	refusedAs(t, rename("in.mp4", "folder/new.mp4"), "folder/new.mp4")
	refusedAs(t, rename("folder/secret.mp4", "new.mp4"), "folder/secret.mp4")

	var link *os.LinkError
	if err := folder.Rename("folder/secret.mp4", "new.mp4"); !errors.As(err, &link) ||
		link.Old != "folder/secret.mp4" || link.New != "new.mp4" {
		t.Errorf("%v, want both names", err)
	}

	if err := rename("in.mp4", "out.mp4"); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(filepath.Join(job, "out.mp4")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the output should replace the link: %v, %v", info, err)
	}

	outsideUnchanged(t, outside)
}

func TestJobFolder_makingAFolder(t *testing.T) {
	t.Parallel()

	folder, _, outside := newJobFolder(t)

	for _, all := range []bool{false, true} {
		rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
			if all {
				_ = fs.MkdirAll("folder/new", 0o755)
			} else {
				_ = fs.Mkdir("folder/new", 0o755)
			}

			return afmpeg.Result{}, nil
		})

		_, err := rt.Run(t.Context(), folder)
		refusedAs(t, err, "folder/new")
	}

	outsideUnchanged(t, outside)
}

func TestJobFolder_theRestOfTheFilesystem(t *testing.T) {
	t.Parallel()

	folder, _, outside := newJobFolder(t)

	now := time.Now()

	for what, do := range map[string]func(name string) error{
		"stat":    func(name string) error { _, err := folder.Stat(name); return err }, //nolint:nlreturn // one line
		"chmod":   func(name string) error { return folder.Chmod(name, 0o600) },
		"chown":   func(name string) error { return folder.Chown(name, os.Getuid(), os.Getgid()) },
		"chtimes": func(name string) error { return folder.Chtimes(name, now, now) },
	} {
		if err := do("in.mp4"); err != nil {
			t.Errorf("%s inside: %v", what, err)
		}

		if err := do("folder/secret.mp4"); !errors.Is(err, afmpeg.ErrOutsideJobFolder) {
			t.Errorf("%s outside: %v, want ErrOutsideJobFolder", what, err)
		}
	}

	for what, remove := range map[string]func(name string) error{"remove": folder.Remove, "remove all": folder.RemoveAll} {
		if err := remove("folder/secret.mp4"); !errors.Is(err, afmpeg.ErrOutsideJobFolder) {
			t.Errorf("%s outside: %v, want ErrOutsideJobFolder", what, err)
		}
	}

	for _, link := range []string{"out.mp4", "full.mp4"} {
		if err := folder.Remove(link); err != nil {
			t.Errorf("removing the link %s: %v", link, err)
		}
	}

	outsideUnchanged(t, outside)
}

// On WebAssembly the engine's calls arrive through the filesystem bridge.
func TestJobFolder_throughTheWebAssemblyBridge(t *testing.T) {
	t.Parallel()

	for name, allowed := range folderNames {
		folder, _, outside := newJobFolder(t)
		bridge := vfs.New(folder)

		_, statErr := bridge.Stat(name)
		_, readErr := bridge.OpenFile(name, experimentalsys.O_RDONLY, 0)
		_, writeErr := bridge.OpenFile(name, experimentalsys.O_RDWR|experimentalsys.O_CREAT|experimentalsys.O_TRUNC, 0o644)

		for what, errno := range map[string]experimentalsys.Errno{"stat": statErr, "read": readErr, "write": writeErr} {
			if (errno == 0) != allowed {
				t.Errorf("%s %q: %v, want allowed %v", what, name, errno, allowed)
			}
		}

		outsideUnchanged(t, outside)
	}
}

// The sandbox refuses these names before the folder sees them.
func TestJobFolder_aNameTheSandboxRefuses(t *testing.T) {
	t.Parallel()

	folder, job, outside := newJobFolder(t)
	rt := newTestRuntime(t)

	_, err := rt.Run(t.Context(), folder, "create-exactly", "../new.mp4")
	refusedAs(t, err, "../new.mp4")

	if _, err := rt.Run(t.Context(), afero.NewMemMapFs(), "create-exactly", "../new.mp4"); err != nil {
		t.Errorf("another filesystem: %v", err)
	}

	if _, err := rt.Run(t.Context(), folder, "create-exactly", "made.mp4"); err != nil {
		t.Errorf("a name in the folder: %v", err)
	}

	if _, err := os.Stat(filepath.Join(job, "made.mp4")); err != nil {
		t.Error(err)
	}

	outsideUnchanged(t, outside)
}

func TestJobFolder_aJobThatFailsAnotherWayKeepsItsOwnError(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)
	broken := errors.New("the engine broke")

	rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
		_, _ = fs.Open("out.mp4")

		return afmpeg.Result{}, broken
	})

	_, err := rt.Run(t.Context(), folder)
	refusedAs(t, err, "out.mp4")

	if !errors.Is(err, broken) {
		t.Errorf("%v, want the engine's error too", err)
	}

	// A refusal is one job's: the next job on the same folder starts clean.
	rt = folderRuntime(t, func(context.Context, afero.Fs) (afmpeg.Result, error) {
		return afmpeg.Result{ExitCode: 1}, nil
	})

	if res, err := rt.Run(t.Context(), folder); err != nil || res.ExitCode != 1 {
		t.Errorf("an ordinary failure: %+v, %v", res, err)
	}
}

func TestJobFolder_aRefusalOfAnyKindIsRemembered(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)

	for what, do := range map[string]func(afero.Fs) error{
		"stat":   func(fs afero.Fs) error { _, err := fs.Stat("folder/secret.mp4"); return err }, //nolint:nlreturn // one line
		"remove": func(fs afero.Fs) error { return fs.Remove("folder/secret.mp4") },
	} {
		for _, exit := range []int{0, 1} {
			rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
				if do(fs) == nil {
					t.Errorf("%s worked", what)
				}

				return afmpeg.Result{ExitCode: exit}, nil
			})

			if _, err := rt.Run(t.Context(), folder); errors.Is(err, afmpeg.ErrOutsideJobFolder) != (exit == 1) {
				t.Errorf("%s, exit %d: %v", what, exit, err)
			}
		}
	}
}

func TestJobFolder_closedDuringAJob(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)

	rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
		_ = folder.Close()
		_, _ = fs.Open("in.mp4")

		return afmpeg.Result{}, nil
	})

	if _, err := rt.Run(t.Context(), folder); !errors.Is(err, os.ErrClosed) {
		t.Errorf("%v, want ErrClosed", err)
	}
}

func TestJobFolder_whatCountsAsWriting(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)

	for flag, writes := range map[int]bool{
		os.O_RDONLY: false, os.O_WRONLY: true, os.O_RDWR: true, os.O_RDONLY | os.O_CREATE: true,
	} {
		rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
			_, _ = fs.OpenFile("out.mp4", flag, 0o644)

			return afmpeg.Result{}, nil
		})

		if _, err := rt.Run(t.Context(), folder); errors.Is(err, afmpeg.ErrOutsideJobFolder) != writes {
			t.Errorf("flag %#x: %v, want an error: %v", flag, err, writes)
		}
	}
}

func TestJobFolder_theErrorNamesTheFirstRefusal(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)

	for flag, exit := range map[int]int{os.O_RDONLY: 1, os.O_WRONLY: 0} {
		rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
			_, _ = fs.OpenFile("out.mp4", flag, 0)
			_, _ = fs.OpenFile("folder/secret.mp4", flag, 0)

			return afmpeg.Result{ExitCode: exit}, nil
		})

		_, err := rt.Run(t.Context(), folder)
		refusedAs(t, err, "out.mp4")
	}
}

// os.Root refuses any mode bit it doesn't know, which other filesystems ignore.
func TestJobFolder_ignoresModeBitsItCannotSet(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)
	mode := os.ModeSetgid | os.ModeDir | 0o755

	f, err := folder.OpenFile("mode.mkv", os.O_WRONLY|os.O_CREATE, mode)
	if err != nil {
		t.Fatal(err)
	}

	if err := errors.Join(f.Close(), folder.Mkdir("mode", mode), folder.MkdirAll("mode/a/b", mode)); err != nil {
		t.Error(err)
	}
}

func TestJobFolder_aWrappedFolderIsStillRecognised(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)

	rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
		_, _ = fs.Open("out.mp4")

		return afmpeg.Result{ExitCode: 1}, nil
	})

	_, err := rt.Run(t.Context(), afero.NewReadOnlyFs(folder))
	refusedAs(t, err, "out.mp4")
}

// The engine reports a probe it couldn't do in its answer, and exits with success.
func TestJobFolder_aProbeOfARefusedFile(t *testing.T) {
	t.Parallel()

	folder, _, _ := newJobFolder(t)

	rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
		_, _ = fs.Open("out.mp4")

		return afmpeg.Result{Stdout: `{"inputs":[{"error":"open failed"}]}`}, nil
	})

	_, err := rt.Probe(t.Context(), folder, "out.mp4")
	refusedAs(t, err, "out.mp4")

	rt = folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
		_, _ = fs.Open("out.mp4")

		return afmpeg.Result{ExitCode: 1}, nil
	})

	_, err = rt.Probe(t.Context(), folder, "out.mp4")
	refusedAs(t, err, "out.mp4")
}

func TestJobFolder_aLinkSwappedWhileFilesAreOpened(t *testing.T) {
	t.Parallel()

	folder, job, outside := newJobFolder(t)
	name := filepath.Join(job, "swap")

	stop, stopped := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(stopped)

		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}

			target := []string{"sub", "../outside"}[i%2]
			_ = os.Symlink(target, name+".new")
			_ = os.Rename(name+".new", name)
		}
	}()

	if err := os.WriteFile(filepath.Join(job, "sub", "secret.mp4"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}

	opened := 0

	for range 20000 {
		f, err := folder.Open("swap/secret.mp4")
		if err != nil {
			continue
		}

		opened++

		if got, _ := io.ReadAll(f); string(got) != "inside" {
			t.Errorf("read %q", got)
		}

		_ = f.Close()

		if f, err := folder.Create("swap/new.mp4"); err == nil {
			_ = f.Close()
		}
	}

	close(stop)
	<-stopped

	if opened == 0 {
		t.Error("the link was never followed, so this proved nothing")
	}

	outsideUnchanged(t, outside)
}

func TestOpenJobFolder_needsAFolder(t *testing.T) {
	t.Parallel()

	if _, err := afmpeg.OpenJobFolder(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing folder: %v", err)
	}

	folder, _, _ := newJobFolder(t)
	if err := folder.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := folder.Open("in.mp4"); !errors.Is(err, os.ErrClosed) {
		t.Errorf("after Close: %v, want ErrClosed", err)
	}
}
