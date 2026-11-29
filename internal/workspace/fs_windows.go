package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func winHandle(file *os.File) windows.Handle { return windows.Handle(file.Fd()) }

func openRoot(path string) (*os.File, error) {
	volume := filepath.VolumeName(path)
	start := volume + "\\"
	name, err := windows.UTF16PtrFromString(start)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.FILE_TRAVERSE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	root := os.NewFile(uintptr(handle), start)
	rest := strings.TrimPrefix(path[len(volume):], "\\")
	if rest == "" {
		return root, nil
	}
	for _, part := range strings.Split(rest, "\\") {
		child, err := openAt(root, part, true)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}

func relativeHandle(dir *os.File, name string, access, share, disposition, options uint32, sd *windows.SECURITY_DESCRIPTOR) (windows.Handle, error) {
	if len(name) == 0 || strings.ContainsAny(name, "/\\:") || name == "." || name == ".." {
		return 0, ErrUnsafePath
	}
	unicode, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: winHandle(dir), ObjectName: unicode,
		Attributes:         windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
		SecurityDescriptor: sd,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var h windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&h, access|windows.SYNCHRONIZE, &attrs, &status, nil, 0, share,
		disposition, options|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_OPEN_REPARSE_POINT, 0, 0)
	runtime.KeepAlive(dir)
	runtime.KeepAlive(sd)
	if err != nil {
		return 0, windowsError(err)
	}
	return h, nil
}

func windowsError(err error) error {
	switch err {
	case windows.STATUS_OBJECT_NAME_NOT_FOUND, windows.STATUS_OBJECT_PATH_NOT_FOUND:
		return fs.ErrNotExist
	case windows.STATUS_OBJECT_NAME_COLLISION:
		return fs.ErrExist
	case windows.STATUS_REPARSE_POINT_ENCOUNTERED, windows.STATUS_NOT_A_DIRECTORY, windows.STATUS_FILE_IS_A_DIRECTORY:
		return ErrUnsafePath
	default:
		if status, ok := err.(windows.NTStatus); ok {
			errno := status.Errno()
			if errors.Is(errno, windows.ERROR_SHARING_VIOLATION) || errors.Is(errno, windows.ERROR_LOCK_VIOLATION) {
				return errors.Join(ErrConflict, errno)
			}
			return errno
		}
		return err
	}
}

func checkedHandle(dir *os.File, name string, access, share, options uint32) (windows.Handle, error) {
	handle, err := relativeHandle(dir, name, access|windows.FILE_READ_ATTRIBUTES, share, windows.FILE_OPEN, options, nil)
	if err != nil {
		return 0, err
	}
	if err := checkWindowsName(handle, name); err != nil {
		windows.CloseHandle(handle)
		return 0, err
	}
	return handle, nil
}

func checkWindowsName(handle windows.Handle, name string) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DEVICE) != 0 {
		return ErrUnsafePath
	}
	path := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(handle, &path[0], uint32(len(path)), 0)
	if err != nil {
		return err
	}
	if n >= uint32(len(path)) || filepath.Base(windows.UTF16ToString(path[:n])) != name {
		return ErrUnsafePath
	}
	return nil
}

const shareAll = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

func openAt(dir *os.File, name string, directory bool) (*os.File, error) {
	options := uint32(windows.FILE_NON_DIRECTORY_FILE)
	share := uint32(shareAll)
	if directory {
		options, share = windows.FILE_DIRECTORY_FILE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE
	}
	access := uint32(windows.GENERIC_READ)
	if directory {
		access |= windows.FILE_TRAVERSE
	}
	handle, err := checkedHandle(dir, name, access, share, options)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), filepath.Join(dir.Name(), name)), nil
}

func existsAt(dir *os.File, name string) (bool, error) {
	h, err := relativeHandle(dir, name, windows.FILE_READ_ATTRIBUTES, shareAll, windows.FILE_OPEN, 0, nil)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if errors.Is(err, ErrUnsafePath) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	windows.CloseHandle(h)
	return true, nil
}

func lockRoot(dir *os.File) (func(), error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(winHandle(dir), &info); err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(fmt.Sprintf("Global\\Wefto-%08x-%08x%08x",
		info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow))
	if err != nil {
		return nil, err
	}
	// Windows mutex ownership is attached to the OS thread.
	runtime.LockOSThread()
	mutex, err := windows.CreateMutex(nil, false, name)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		runtime.UnlockOSThread()
		return nil, err
	}
	wait, err := windows.WaitForSingleObject(mutex, 0)
	if err != nil || (wait != windows.WAIT_OBJECT_0 && wait != windows.WAIT_ABANDONED) {
		windows.CloseHandle(mutex)
		runtime.UnlockOSThread()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: workspace is locked", ErrConflict)
	}
	return func() {
		windows.ReleaseMutex(mutex)
		windows.CloseHandle(mutex)
		runtime.UnlockOSThread()
	}, nil
}

func checkVolume(root, dir *os.File) error {
	if err := localVolume(dir); err != nil {
		return err
	}
	var a, b windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(winHandle(root), &a); err != nil {
		return err
	}
	if err := windows.GetFileInformationByHandle(winHandle(dir), &b); err != nil {
		return err
	}
	if a.VolumeSerialNumber != b.VolumeSerialNumber {
		return ErrUnsupported
	}
	return nil
}

func localVolume(dir *os.File) error {
	volume, err := windows.UTF16PtrFromString(filepath.VolumeName(dir.Name()) + "\\")
	if err != nil {
		return err
	}
	if windows.GetDriveType(volume) != windows.DRIVE_FIXED {
		return ErrUnsupported
	}
	var name [32]uint16
	if err := windows.GetVolumeInformationByHandle(winHandle(dir), nil, 0, nil, nil, nil, &name[0], uint32(len(name))); err != nil {
		return err
	}
	if windows.UTF16ToString(name[:]) != "NTFS" {
		return ErrUnsupported
	}
	return nil
}

func privateSecurity() (*windows.SECURITY_DESCRIPTOR, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	dacl := "D:P(A;OICI;FA;;;SY)"
	if !u.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		dacl = "D:P(A;OICI;FA;;;" + u.User.Sid.String() + ")(A;OICI;FA;;;SY)"
	}
	return windows.SecurityDescriptorFromString(dacl)
}

func createAt(dir *os.File, name string, _ os.FileMode) (*os.File, error) {
	sd, err := privateSecurity()
	if err != nil {
		return nil, err
	}
	h, err := relativeHandle(dir, name, windows.GENERIC_WRITE|windows.FILE_READ_ATTRIBUTES|windows.WRITE_DAC|windows.WRITE_OWNER,
		shareAll, windows.FILE_CREATE, windows.FILE_NON_DIRECTORY_FILE|windows.FILE_WRITE_THROUGH, sd)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), filepath.Join(dir.Name(), name)), nil
}

func mkdirAt(dir *os.File, name string) error {
	sd, err := privateSecurity()
	if err != nil {
		return err
	}
	handle, err := relativeHandle(dir, name, windows.FILE_READ_ATTRIBUTES,
		shareAll, windows.FILE_CREATE, windows.FILE_DIRECTORY_FILE, sd)
	if err != nil {
		return err
	}
	return windows.CloseHandle(handle)
}

func privateDir(dir *os.File) error {
	expected, err := privateSecurity()
	if err != nil {
		return err
	}
	actual, err := windows.GetSecurityInfo(winHandle(dir), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if actual.String() != expected.String() {
		return fmt.Errorf("%w: unexpected private directory ACL", ErrUnsafePath)
	}
	return nil
}

// NTFS files are flushed through their handles. Windows has no portable
// equivalent to fsync on a directory handle opened for enumeration.
func syncDir(*os.File) error       { return nil }
func syncFile(file *os.File) error { return file.Sync() }

func setMode(file *os.File, mode os.FileMode) error {
	if mode.Perm()&0200 == 0 {
		// Replacing a read-only Windows target is a conflict.
		return ErrConflict
	}
	return nil
}

func copyAccess(from, to *os.File) error {
	flags := windows.SECURITY_INFORMATION(windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION)
	sd, err := windows.GetSecurityInfo(winHandle(from), windows.SE_FILE_OBJECT, flags)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	group, _, err := sd.Group()
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	if control&windows.SE_DACL_PROTECTED != 0 {
		flags |= windows.PROTECTED_DACL_SECURITY_INFORMATION
	} else {
		flags |= windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	}
	err = windows.SetSecurityInfo(winHandle(to), windows.SE_FILE_OBJECT, flags, owner, group, acl, nil)
	runtime.KeepAlive(sd)
	return err
}

func publishAt(src *os.File, temp string, dst *os.File, name string, replace bool) error {
	handle, err := checkedHandle(src, temp, windows.DELETE, shareAll, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	target, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	type renameInfo struct {
		flags uint32
		dir   windows.Handle
		size  uint32
		name  [256]uint16
	}
	if len(target) > 256 {
		return ErrUnsafePath
	}
	info := renameInfo{dir: winHandle(dst), size: uint32(2 * (len(target) - 1))}
	if replace {
		info.flags = 1
	}
	copy(info.name[:], target)
	var status windows.IO_STATUS_BLOCK
	err = windows.NtSetInformationFile(handle, &status, (*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Offsetof(info.name))+info.size, windows.FileRenameInformation)
	runtime.KeepAlive(dst)
	err = windowsError(err)
	// NTFS can report access denied when an open destination denies deletion.
	if replace && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return errors.Join(ErrConflict, err)
	}
	return err
}

func removeAt(dir *os.File, name string, directory bool) error {
	options := uint32(windows.FILE_NON_DIRECTORY_FILE)
	if directory {
		options = windows.FILE_DIRECTORY_FILE
	}
	handle, err := checkedHandle(dir, name, windows.DELETE, shareAll, options)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	var status windows.IO_STATUS_BLOCK
	deleteFile := byte(1)
	return windowsError(windows.NtSetInformationFile(handle, &status, &deleteFile, 1, windows.FileDispositionInformation))
}

func newFileMode() os.FileMode { return 0666 }

func directoryIdentity(dir *os.File) (string, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(winHandle(dir), &info); err != nil {
		return "", err
	}
	return fmt.Sprintf("%08x-%08x%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}
