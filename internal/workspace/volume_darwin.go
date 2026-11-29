package workspace

import (
	"encoding/binary"
	"os"
	"unsafe"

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

// Refuse an ACL-bearing file on Darwin until we can copy its extended
// security attributes. The mode and owner are preserved for plain files.
func copyACL(from, to *os.File) error {
	for _, file := range []*os.File{from, to} {
		// attrlist requests ATTR_CMN_EXTENDED_SECURITY. The returned
		// attrreference length is zero when the file has no extension.
		attributes := [6]uint32{5, 0x00400000}
		buffer := make([]byte, 65536)
		_, _, result := unix.Syscall6(unix.SYS_FGETATTRLIST, file.Fd(), uintptr(unsafe.Pointer(&attributes)), uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), 0, 0)
		if result != 0 {
			return result
		}
		if binary.NativeEndian.Uint32(buffer[8:12]) != 0 {
			return ErrUnsupported
		}
	}
	return nil
}

func renameExclusive(src *os.File, from string, dst *os.File, to string) error {
	return unix.RenameatxNp(dirfd(src), from, dirfd(dst), to, unix.RENAME_EXCL)
}
