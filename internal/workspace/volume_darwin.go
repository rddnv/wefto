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
	kind := unix.ByteSliceToString(stat.Fstypename[:])
	if stat.Flags&unix.MNT_LOCAL == 0 || (kind != "apfs" && kind != "hfs") {
		return ErrUnsupported
	}
	return nil
}
