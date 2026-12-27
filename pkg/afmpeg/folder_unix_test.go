//go:build unix

package afmpeg_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/pkg/afmpeg"
)

// newSpecialFolder makes a job folder with a pipe that nothing has open and a
// socket, and a link to each.
func newSpecialFolder(t *testing.T) (*afmpeg.JobFolder, string) {
	t.Helper()

	folder, job, _ := newJobFolder(t)

	// A socket's full path may be too long to bind, so make it somewhere short.
	short, err := os.MkdirTemp("", "s")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(short) })

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(short, "s"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	if err := errors.Join(
		syscall.Mkfifo(filepath.Join(job, "pipe.mp4"), 0o600),
		os.Link(filepath.Join(short, "s"), filepath.Join(job, "socket.mp4")),
		os.Symlink("pipe.mp4", filepath.Join(job, "to-pipe.mp4")),
		os.Symlink("socket.mp4", filepath.Join(job, "to-socket.mp4")),
	); err != nil {
		t.Fatal(err)
	}

	return folder, job
}

// within fails the test if do is still waiting after a few seconds.
func within(t *testing.T, what string, do func() error) error {
	t.Helper()

	done := make(chan error, 1)
	go func() { done <- do() }()

	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s is still waiting", what)

		return nil
	}
}

func TestJobFolder_onlyFilesAndFolders(t *testing.T) {
	t.Parallel()

	folder, _ := newSpecialFolder(t)

	for _, name := range []string{"pipe.mp4", "/pipe.mp4", "to-pipe.mp4", "socket.mp4", "to-socket.mp4"} {
		for how, flag := range map[string]int{
			"read": os.O_RDONLY, "write": os.O_WRONLY, "both": os.O_RDWR,
			"create": os.O_RDWR | os.O_CREATE | os.O_TRUNC,
		} {
			writes := flag != os.O_RDONLY

			var asked *os.PathError
			if err := within(t, how+" "+name, func() error {
				_, err := folder.OpenFile(name, flag, 0o644)

				return err
			}); !errors.As(err, &asked) || asked.Path != name || !errors.Is(err, afmpeg.ErrNotRegularFile) {
				t.Errorf("%s %s without a job: %v, want ErrNotRegularFile with the name", how, name, err)
			}

			for _, exit := range []int{0, 1} {
				rt := folderRuntime(t, func(_ context.Context, fs afero.Fs) (afmpeg.Result, error) {
					if f, err := fs.OpenFile(name, flag, 0o644); err == nil {
						_ = f.Close()

						t.Errorf("%s %s worked", how, name)
					}

					return afmpeg.Result{ExitCode: exit}, nil
				})

				err := within(t, how+" "+name, func() error {
					_, err := rt.Run(t.Context(), folder)

					return err
				})

				if fails := writes || exit != 0; errors.Is(err, afmpeg.ErrNotRegularFile) != fails {
					t.Errorf("%s %s, exit %d: %v, want an error: %v", how, name, exit, err, fails)
				} else if fails && !strings.Contains(err.Error(), `"`+name+`"`) {
					t.Errorf("%v doesn't name %q", err, name)
				}

				if errors.Is(err, afmpeg.ErrOutsideJobFolder) {
					t.Errorf("%s %s: %v, but it is inside", how, name, err)
				}
			}
		}
	}
}

func TestJobFolder_aFolderStillOpens(t *testing.T) {
	t.Parallel()

	folder, _ := newSpecialFolder(t)

	names, err := afero.ReadDir(folder, "sub")
	if err != nil || len(names) != 1 {
		t.Errorf("%v, %v, want the one entry", names, err)
	}
}

// A pipe swapped in for a file must not get past the check either.
func TestJobFolder_aPipeSwappedWhileFilesAreOpened(t *testing.T) {
	t.Parallel()

	folder, job := newSpecialFolder(t)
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

			_ = os.Link(filepath.Join(job, []string{"in.mp4", "pipe.mp4"}[i%2]), name+".new")
			_ = os.Rename(name+".new", name)
			_ = os.Remove(name + ".new")
		}
	}()

	opened, refused := 0, 0

	_ = within(t, "opening", func() error {
		for range 5000 {
			f, err := folder.Open("swap")

			switch {
			case errors.Is(err, afmpeg.ErrNotRegularFile):
				refused++
			case err == nil:
				opened++

				if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
					t.Errorf("opened %v, %v", info, err)
				}

				_ = f.Close()
			}
		}

		return nil
	})

	close(stop)
	<-stopped

	if opened == 0 || refused == 0 {
		t.Errorf("opened %d and refused %d, so this proved nothing", opened, refused)
	}
}
