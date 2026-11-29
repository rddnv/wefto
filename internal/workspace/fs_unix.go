//go:build darwin || linux

package workspace

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func openRoot(path string) (*os.File, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	dir := os.NewFile(uintptr(fd), "/")
	if path == "/" {
		return dir, nil
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		child, err := openAt(dir, part, true)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = child
	}
	return dir, nil
}

func dirfd(dir *os.File) int { return int(dir.Fd()) }

func openAt(dir *os.File, name string, directory bool) (*os.File, error) {
	// Check before opening so ordinary FIFOs, devices and sockets are never opened.
	var stat unix.Stat_t
	if err := unix.Fstatat(dirfd(dir), name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nil, err
	}
	kind := stat.Mode & unix.S_IFMT
	if (directory && kind != unix.S_IFDIR) || (!directory && kind != unix.S_IFREG) {
		return nil, ErrUnsafePath
	}
	if err := exactName(dir, name); err != nil {
		return nil, err
	}
	flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
	if directory {
		flags |= unix.O_DIRECTORY
	}
	fd, err := unix.Openat(dirfd(dir), name, flags, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
			return nil, ErrUnsafePath
		}
		return nil, err
	}
	file := os.NewFile(uintptr(fd), filepath.Join(dir.Name(), name))
	var opened unix.Stat_t
	if err := unix.Fstat(fd, &opened); err != nil {
		file.Close()
		return nil, err
	}
	if opened.Dev != stat.Dev || opened.Ino != stat.Ino || opened.Mode&unix.S_IFMT != kind {
		file.Close()
		return nil, ErrConflict
	}
	return file, nil
}

func exactName(dir *os.File, name string) error {
	fd, err := unix.Openat(dirfd(dir), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	list := os.NewFile(uintptr(fd), dir.Name())
	defer list.Close()
	for {
		names, err := list.Readdirnames(128)
		for _, actual := range names {
			if name == actual {
				return nil
			}
		}
		if err == io.EOF {
			return ErrUnsafePath
		}
		if err != nil {
			return err
		}
	}
}

func existsAt(dir *os.File, name string) (bool, error) {
	var stat unix.Stat_t
	err := unix.Fstatat(dirfd(dir), name, &stat, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}
	return err == nil, err
}

func lockRoot(dir *os.File) (func(), error) {
	// Use an independent open description even for concurrent calls on one Workspace.
	fd, err := unix.Openat(dirfd(dir), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		unix.Close(fd)
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: workspace is locked", ErrConflict)
		}
		return nil, err
	}
	return func() { unix.Close(fd) }, nil
}

func checkVolume(root, dir *os.File) error {
	var a, b unix.Stat_t
	if err := unix.Fstat(dirfd(root), &a); err != nil {
		return err
	}
	if err := unix.Fstat(dirfd(dir), &b); err != nil {
		return err
	}
	if a.Dev != b.Dev {
		return ErrUnsupported
	}
	return localVolume(dir)
}

func createAt(dir *os.File, name string, mode os.FileMode) (*os.File, error) {
	fd, err := unix.Openat(dirfd(dir), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, uint32(mode.Perm()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), filepath.Join(dir.Name(), name)), nil
}

func mkdirAt(dir *os.File, name string) error {
	return unix.Mkdirat(dirfd(dir), name, 0700)
}

func privateDir(dir *os.File) error {
	var stat unix.Stat_t
	if err := unix.Fstat(dirfd(dir), &stat); err != nil {
		return err
	}
	if stat.Uid != uint32(unix.Geteuid()) || stat.Mode&0077 != 0 {
		return ErrUnsafePath
	}
	return nil
}

func setMode(file *os.File, mode os.FileMode) error {
	if mode&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return ErrUnsupported
	}
	return file.Chmod(mode.Perm())
}

func copyAccess(from, to *os.File) error {
	var original, created unix.Stat_t
	if err := unix.Fstat(dirfd(from), &original); err != nil {
		return err
	}
	if err := unix.Fstat(dirfd(to), &created); err != nil {
		return err
	}
	if original.Uid != created.Uid || original.Gid != created.Gid {
		if err := to.Chown(int(original.Uid), int(original.Gid)); err != nil {
			return err
		}
	}
	return copyACL(from, to)
}

func syncDir(dir *os.File) error { return dir.Sync() }

func syncFile(file *os.File) error { return file.Sync() }

func publishAt(src *os.File, temp string, dst *os.File, name string, replace bool) error {
	if replace {
		return unix.Renameat(dirfd(src), temp, dirfd(dst), name)
	}
	return renameExclusive(src, temp, dst, name)
}

func removeAt(dir *os.File, name string, directory bool) error {
	flags := 0
	if directory {
		flags = unix.AT_REMOVEDIR
	}
	return unix.Unlinkat(dirfd(dir), name, flags)
}

func newFileMode() os.FileMode { return 0600 }

func directoryIdentity(dir *os.File) (string, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(dirfd(dir), &stat); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x-%x", stat.Dev, stat.Ino), nil
}
