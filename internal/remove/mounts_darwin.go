package remove

import "golang.org/x/sys/unix"

func mountPoints() ([]string, error) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	buf := make([]unix.Statfs_t, n+8)
	if n, err = unix.Getfsstat(buf, unix.MNT_NOWAIT); err != nil {
		return nil, err
	}
	var out []string
	for _, fs := range buf[:n] {
		out = append(out, unix.ByteSliceToString(fs.Mntonname[:]))
	}
	return out, nil
}
