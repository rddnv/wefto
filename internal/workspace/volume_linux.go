package workspace

import (
	"os"

	"golang.org/x/sys/unix"
)

func localVolume(dir *os.File) error {
	var stat unix.Statfs_t
	if err := unix.Fstatfs(dirfd(dir), &stat); err != nil {
		return err
	}
	switch uint32(stat.Type) {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.TMPFS_MAGIC, unix.OVERLAYFS_SUPER_MAGIC:
		return nil
	}
	return ErrUnsupported
}

// Apply the access ACL before setting mode, which also preserves its mask.
func copyACL(from, to *os.File) error {
	const name = "system.posix_acl_access"
	size, err := unix.Fgetxattr(dirfd(from), name, nil)
	if err == unix.ENODATA || err == unix.ENOTSUP {
		err = unix.Fremovexattr(dirfd(to), name)
		if err == unix.ENODATA || err == unix.ENOTSUP {
			return nil
		}
		return err
	}
	if err != nil {
		return err
	}
	if size > 65536 {
		return ErrUnsupported
	}
	data := make([]byte, size)
	n, err := unix.Fgetxattr(dirfd(from), name, data)
	if err != nil {
		return err
	}
	return unix.Fsetxattr(dirfd(to), name, data[:n], 0)
}

func renameExclusive(src *os.File, from string, dst *os.File, to string) error {
	return unix.Renameat2(dirfd(src), from, dirfd(dst), to, unix.RENAME_NOREPLACE)
}
