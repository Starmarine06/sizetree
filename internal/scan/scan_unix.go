//go:build linux || darwin

package scan

import (
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func canonical(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

func (s *scanner) prepare(root string) {
	s.ids = &idSet{}
	var st unix.Stat_t
	if unix.Stat(root, &st) == nil {
		s.dev = uint64(st.Dev)
	}
}

// list reads one folder, asking about each name relative to the open folder.
// Symlinks are never followed and other drives are not entered.
func (s *scanner) list(n *Node, path string) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		s.failNode(n, path, err)
		return
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		s.failNode(n, path, err)
	}

	fd := int(f.Fd())
	var files, dirs, bytes int64
	for _, name := range names {
		if s.ctx.Err() != nil {
			return
		}
		var st unix.Stat_t
		if err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if err != unix.ENOENT { // deleted since it was listed
				s.failNode(n, path, err)
			}
			continue
		}
		c := &Node{Name: name, Parent: n, ModTime: fileTime(time.Unix(st.Mtim.Unix()))}
		kind := uint32(st.Mode) & unix.S_IFMT
		if kind == unix.S_IFDIR {
			c.Flags |= Dir
			if uint64(st.Dev) != s.dev {
				c.Flags |= Mount
			}
			dirs++
		} else {
			files++
			if kind == unix.S_IFLNK {
				c.Flags |= Link
			}
			c.Logical = int64(st.Size)
			c.Size = int64(st.Blocks) * 512
			if uint64(st.Nlink) > 1 && c.Size > 0 && s.ids.seen(uint64(st.Ino)) {
				c.Flags |= Hardlink
				c.Size = 0
			}
			bytes += c.Size
		}
		n.Children = append(n.Children, c)
	}
	s.prog.Files.Add(files)
	s.prog.Dirs.Add(dirs)
	s.prog.Bytes.Add(bytes)
}
