//go:build unix

package native

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

const othersMayWrite = 0o022

// maxLinks is Linux's own limit on the links in one path.
const maxLinks = 40

// checkPrivate refuses a cache directory that a user other than uid could change
// or replace. It follows the path as the kernel does and checks every directory and
// link met, as far as the path exists.
func checkPrivate(dir string, uid int) error {
	if err := checkPath(dir, uid); !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}

func checkPath(dir string, uid int) error {
	dir, err := absolute(dir)
	if err != nil {
		return err
	}

	at, left, links := "/", strings.Split(dir, "/"), 0

	if err := checkDir(at, uid, true); err != nil {
		return err
	}

	for len(left) > 0 {
		next := filepath.Join(at, left[0])
		left = left[1:]

		info, err := os.Lstat(next)
		if err != nil {
			return errors.Wrap(err, "native: driver cache")
		}

		if info.Mode()&os.ModeSymlink == 0 {
			if err := checkDir(next, uid, true); err != nil {
				return err
			}

			at = next

			continue
		}

		if links++; links > maxLinks {
			return errors.Newf("native: driver cache: %q has too many links", dir)
		}

		target, err := readOwnedLink(next, info, uid)
		if err != nil {
			return err
		}

		if filepath.IsAbs(target) {
			at = "/"
		}

		left = append(strings.Split(target, "/"), left...)
	}

	return checkDir(at, uid, false)
}

// absolute is filepath.Abs without the cleaning, which drops a link that a ".."
// follows.
func absolute(dir string) (string, error) {
	if filepath.IsAbs(dir) {
		return dir, nil
	}

	wd, err := os.Getwd()

	return wd + "/" + dir, errors.Wrap(err, "native: driver cache")
}

// readOwnedLink reads a link, and refuses another user's.
func readOwnedLink(link string, info os.FileInfo, uid int) (string, error) {
	if owner, ok := info.Sys().(*syscall.Stat_t); !ok || !trustedOwner(owner, uid) {
		return "", notOurs(link)
	}

	target, err := os.Readlink(link)

	return target, errors.Wrap(err, "native: driver cache")
}

// checkDir checks one directory. above says that it is above the cache.
func checkDir(dir string, uid int, above bool) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return errors.Wrap(err, "native: driver cache")
	}

	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !trustedOwner(owner, uid) {
		return notOurs(dir)
	}

	if info.Mode().Perm()&othersMayWrite == 0 || above && othersCannotReplaceIn(info.Mode(), owner) {
		return nil
	}

	return errors.Newf("native: driver cache: %q can be written by other users (mode %#o); "+
		"remove that permission, set XDG_CACHE_HOME to a private directory, or "+allowIt, dir, info.Mode().Perm())
}

func notOurs(name string) error {
	return errors.Newf("native: driver cache: %q belongs to another user; "+
		"set XDG_CACHE_HOME or HOME to a directory of your own, or "+allowIt, name)
}

// othersCannotReplaceIn accepts two kinds of open directory above the cache. In a
// sticky one, such as /tmp, only an entry's owner can replace it. One open to the
// owner's private group, which has the owner's number, is what a umask of 002 makes.
func othersCannotReplaceIn(mode os.FileMode, owner *syscall.Stat_t) bool {
	const onlyGroupMayWrite = 0o020

	return mode&os.ModeSticky != 0 || mode.Perm()&othersMayWrite == onlyGroupMayWrite && owner.Gid == owner.Uid
}

// ownFile reports whether path is an ordinary file, and no link, that only uid or
// root can change.
func ownFile(path string, uid int) bool {
	info, err := os.Lstat(path) //nolint:gosec // path is content-addressed in our cache
	if err != nil {
		return false
	}

	owner, ok := info.Sys().(*syscall.Stat_t)

	return ok && trustedOwner(owner, uid) && info.Mode().IsRegular() && info.Mode().Perm()&othersMayWrite == 0
}

// trustedOwner accepts root as well as uid, because root can change the driver
// wherever it is kept.
func trustedOwner(owner *syscall.Stat_t, uid int) bool {
	return owner.Uid == 0 || int(owner.Uid) == uid
}
