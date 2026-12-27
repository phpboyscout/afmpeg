package afmpeg

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/afero"
	"gitlab.com/phpboyscout/go/errors"
)

// ErrOutsideJobFolder is returned for a job that needed a file a JobFolder
// refused, because its name or a link leads out of the folder.
var ErrOutsideJobFolder = errors.NewSentinel("afmpeg.outside_job_folder", "afmpeg: the file is outside the job folder")

// ErrNotRegularFile is returned for a job that needed a file a JobFolder refused,
// because it is a pipe, a socket or a device.
var ErrNotRegularFile = errors.NewSentinel("afmpeg.not_regular_file", "afmpeg: not a regular file")

var errFolderClosed = errors.Wrap(fs.ErrClosed, "afmpeg: the job folder")

const permissionBits = 0o777 // all that os.Root accepts

// JobFolder is a folder on disk that links can't lead out of, and in which only
// files and folders can be opened. It is an afero.Fs, so pass it to a job like any
// other filesystem.
type JobFolder struct {
	root    *os.Root
	escapes error // what root's errors wrap when a path leads out
}

var _ afero.Fs = (*JobFolder)(nil)

// OpenJobFolder opens dir for jobs to read and write. Close it once the last job
// using it has returned.
func OpenJobFolder(dir string) (*JobFolder, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.Wrap(err, "afmpeg: open job folder")
	}

	// The standard library doesn't export this error, so provoke it.
	_, err = root.Stat("..")

	var refused *fs.PathError
	if !errors.As(err, &refused) {
		_ = root.Close()

		return nil, errors.Newf("afmpeg: open job folder: a path that leads out gave %v", err)
	}

	return &JobFolder{root: root, escapes: refused.Err}, nil
}

// Close releases the folder. No job can open a file in it afterwards.
func (f *JobFolder) Close() error {
	return errors.Wrap(f.root.Close(), "afmpeg: close job folder")
}

// Name implements afero.Fs.
func (f *JobFolder) Name() string { return "JobFolder" }

// Create implements afero.Fs.
func (f *JobFolder) Create(name string) (afero.File, error) {
	return f.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666) //nolint:mnd // what os.Create uses
}

// Open implements afero.Fs.
func (f *JobFolder) Open(name string) (afero.File, error) {
	return f.OpenFile(name, os.O_RDONLY, 0)
}

// OpenFile implements afero.Fs. It opens only files and folders.
func (f *JobFolder) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	path := inFolder(name)
	notRegular := &fs.PathError{Op: "open", Path: name, Err: ErrNotRegularFile}

	// Without O_NONBLOCK, opening a pipe waits for its other end.
	file, err := f.root.OpenFile(path, flag|syscall.O_NONBLOCK, perm&permissionBits)
	if err != nil {
		if info, statErr := f.root.Stat(path); statErr == nil && !fileOrFolder(info) {
			return nil, notRegular
		}

		return nil, f.refusal("open", name, err)
	}

	info, err := file.Stat()
	if err != nil || !fileOrFolder(info) {
		_ = file.Close()

		if err == nil {
			err = notRegular
		}

		return nil, err
	}

	return file, nil
}

func fileOrFolder(info os.FileInfo) bool { return info.Mode().IsRegular() || info.IsDir() }

// Stat implements afero.Fs.
func (f *JobFolder) Stat(name string) (os.FileInfo, error) {
	info, err := f.root.Stat(inFolder(name))

	return info, f.refusal("stat", name, err)
}

// Mkdir implements afero.Fs.
func (f *JobFolder) Mkdir(name string, perm os.FileMode) error {
	return f.refusal("mkdir", name, f.root.Mkdir(inFolder(name), perm&permissionBits))
}

// MkdirAll implements afero.Fs.
func (f *JobFolder) MkdirAll(name string, perm os.FileMode) error {
	return f.refusal("mkdir", name, f.root.MkdirAll(inFolder(name), perm&permissionBits))
}

// Remove implements afero.Fs. It removes a link, not what the link leads to.
func (f *JobFolder) Remove(name string) error {
	return f.refusal("remove", name, f.root.Remove(inFolder(name)))
}

// RemoveAll implements afero.Fs. It removes a link, not what the link leads to.
func (f *JobFolder) RemoveAll(name string) error {
	return f.refusal("remove", name, f.root.RemoveAll(inFolder(name)))
}

// Rename implements afero.Fs. It replaces a link at newname.
func (f *JobFolder) Rename(oldname, newname string) error {
	err := f.root.Rename(inFolder(oldname), inFolder(newname))
	if refused := f.refused(err); refused != nil {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: refused}
	}

	return err
}

// Chmod implements afero.Fs.
func (f *JobFolder) Chmod(name string, mode os.FileMode) error {
	return f.refusal("chmod", name, f.root.Chmod(inFolder(name), mode))
}

// Chown implements afero.Fs.
func (f *JobFolder) Chown(name string, uid, gid int) error {
	return f.refusal("chown", name, f.root.Chown(inFolder(name), uid, gid))
}

// Chtimes implements afero.Fs.
func (f *JobFolder) Chtimes(name string, atime, mtime time.Time) error {
	return f.refusal("chtimes", name, f.root.Chtimes(inFolder(name), atime, mtime))
}

func (f *JobFolder) refusal(op, name string, err error) error {
	if refused := f.refused(err); refused != nil {
		return &fs.PathError{Op: op, Path: name, Err: refused}
	}

	return err
}

func (f *JobFolder) refused(err error) error {
	switch {
	case errors.Is(err, f.escapes):
		return ErrOutsideJobFolder
	case errors.Is(err, fs.ErrClosed):
		return errFolderClosed
	default:
		return nil
	}
}

// inFolder resolves name as afero.BasePathFs does, where /in.mp4 is in.mp4.
func inFolder(name string) string {
	return filepath.Clean(strings.TrimLeft(filepath.ToSlash(name), "/"))
}

// refusals notes the files a JobFolder refused one job. The caller may have wrapped
// the folder in another filesystem, so it goes by the errors.
type refusals struct {
	afero.Fs

	mu            sync.Mutex
	first, output error
}

func (r *refusals) note(err error, writes bool, names ...string) error {
	var refused error

	switch {
	case errors.Is(err, ErrOutsideJobFolder):
		refused = refusalOf(ErrOutsideJobFolder, names)
	case errors.Is(err, ErrNotRegularFile):
		refused = refusalOf(ErrNotRegularFile, names)
	case errors.Is(err, errFolderClosed):
		refused, writes = errFolderClosed, true // no job can do without the whole folder
	default:
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.first == nil {
		r.first = refused
	}

	if writes && r.output == nil {
		r.output = refused
	}

	return err
}

func refusalOf(reason error, names []string) error {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = strconv.Quote(name)
	}

	return errors.Wrap(reason, strings.Join(quoted, " to "))
}

// ask notes a name that never reached the filesystem, if it would have been refused.
func (r *refusals) ask(name string, writes bool) {
	_, err := r.Fs.Stat(name)
	_ = r.note(err, writes, name)
}

// judge returns the error for a job that ended with err, or that failed without
// one. A refused output fails any job.
func (r *refusals) judge(err error, failed bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	refused := r.output
	if refused == nil && (failed || err != nil) {
		refused = r.first
	}

	switch {
	case refused == nil:
		return err
	case err == nil:
		return refused
	default:
		return errors.Join(err, refused)
	}
}

func (r *refusals) Create(name string) (afero.File, error) {
	f, err := r.Fs.Create(name)

	return f, r.note(err, true, name)
}

func (r *refusals) Open(name string) (afero.File, error) {
	f, err := r.Fs.Open(name)

	return f, r.note(err, false, name)
}

func (r *refusals) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f, err := r.Fs.OpenFile(name, flag, perm)

	return f, r.note(err, flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE) != 0, name)
}

func (r *refusals) Stat(name string) (os.FileInfo, error) {
	info, err := r.Fs.Stat(name)

	return info, r.note(err, false, name)
}

func (r *refusals) Mkdir(name string, perm os.FileMode) error {
	return r.note(r.Fs.Mkdir(name, perm), true, name)
}

func (r *refusals) MkdirAll(name string, perm os.FileMode) error {
	return r.note(r.Fs.MkdirAll(name, perm), true, name)
}

func (r *refusals) Remove(name string) error {
	return r.note(r.Fs.Remove(name), false, name)
}

func (r *refusals) Rename(oldname, newname string) error {
	return r.note(r.Fs.Rename(oldname, newname), true, oldname, newname)
}
