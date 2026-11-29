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
