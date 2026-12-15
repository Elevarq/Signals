package export

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// anonymousHandoff returns a private, unlinked destination file and a
// callback that atomically links the completed file without overwriting
// any existing name. A nil file requests the portable rename path.
func anonymousHandoff(dir string) (*os.File, func(string) error, error) {
	fd, err := unix.Open(dir, unix.O_TMPFILE|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
	switch err {
	case nil:
	case unix.EOPNOTSUPP, unix.EISDIR, unix.EINVAL, unix.ENOSYS, unix.EPERM, unix.EACCES:
		return nil, nil, nil
	default:
		return nil, nil, err
	}
	// AT_EMPTY_PATH can require CAP_DAC_READ_SEARCH. Follow only this
	// process's own descriptor instead. If procfs is hidden, use rename.
	path := fmt.Sprintf("/proc/self/fd/%d", fd)
	f := os.NewFile(uintptr(fd), path)
	if _, err := os.Stat(path); err != nil {
		return nil, nil, f.Close()
	}
	return f, func(final string) error {
		return unix.Linkat(unix.AT_FDCWD, path, unix.AT_FDCWD, final, unix.AT_SYMLINK_FOLLOW)
	}, nil
}
