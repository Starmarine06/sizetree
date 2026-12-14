package scan

import (
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

var buffers = sync.Pool{New: func() any { b := make([]byte, 64<<10); return &b }}

func canonical(path string) string { return longName(path) }

func (s *scanner) prepare(root string) {
	if isNTFS(root) {
		s.ids = &idSet{}
	}
}

// extended turns a path into the \\?\ form, which lifts the 260 character limit
// and stops Windows from rewriting names that end in a dot or space.
func extended(path string) string {
	switch {
	case strings.HasPrefix(path, `\\?\`):
		return path
	case strings.HasPrefix(path, `\\`):
		return `\\?\UNC\` + path[2:]
	}
	return `\\?\` + path
}

// list reads one folder. A single call returns names, sizes, allocation,
// attributes and file IDs for many entries, so no file is opened on its own.
func (s *scanner) list(n *Node, path string) {
	name, err := windows.UTF16PtrFromString(extended(path))
	if err != nil {
		s.failNode(n, path, err)
		return
	}
	h, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		s.failNode(n, path, err)
		return
	}
	defer windows.CloseHandle(h)

	bp := buffers.Get().(*[]byte)
	defer buffers.Put(bp)
	buf := *bp

	class := uint32(windows.FileIdBothDirectoryRestartInfo)
	for s.ctx.Err() == nil {
		err := windows.GetFileInformationByHandleEx(h, class, &buf[0], uint32(len(buf)))
		if err != nil {
			if !errors.Is(err, windows.ERROR_NO_MORE_FILES) && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
				s.failNode(n, path, err)
			}
			return
		}
		class = windows.FileIdBothDirectoryInfo
		s.parse(n, buf)
	}
}

const (
	attrSparse     = 0x200
	attrReparse    = 0x400
	attrOffline    = 0x1000
	attrRecall     = 0x400000
	nameSurrogate  = 0x20000000
	entryHeaderLen = 104
)

// parse decodes a chain of FILE_ID_BOTH_DIR_INFO records.
func (s *scanner) parse(n *Node, buf []byte) {
	le := binary.LittleEndian
	var chars []uint16
	var files, dirs, bytes int64
	for off := 0; ; {
		e := buf[off:]
		next := le.Uint32(e)
		nameLen := int(le.Uint32(e[60:]))
		chars = chars[:0]
		for i := 0; i < nameLen; i += 2 {
			chars = append(chars, le.Uint16(e[entryHeaderLen+i:]))
		}
		name := string(utf16.Decode(chars))
		if name != "." && name != ".." {
			attr := le.Uint32(e[56:])
			c := &Node{Name: name, Parent: n, ModTime: int64(le.Uint64(e[24:]))}
			// For reparse points the EaSize field carries the tag.
			if attr&attrReparse != 0 && le.Uint32(e[64:])&nameSurrogate != 0 {
				c.Flags |= Link
			}
			if attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
				c.Flags |= Dir
				dirs++
			} else {
				files++
				c.Logical = int64(le.Uint64(e[40:]))
				c.Size = int64(le.Uint64(e[48:]))
				if attr&(attrOffline|attrRecall) != 0 {
					c.Flags |= Cloud
				}
				if s.ids != nil && c.Size > 0 && attr&attrSparse == 0 && s.ids.seen(le.Uint64(e[96:])) {
					c.Flags |= Hardlink
					c.Size = 0
				}
				bytes += c.Size
			}
			n.Children = append(n.Children, c)
		}
		if next == 0 {
			break
		}
		off += int(next)
	}
	s.prog.Files.Add(files)
	s.prog.Dirs.Add(dirs)
	s.prog.Bytes.Add(bytes)
}

// longName expands 8.3 short names so protected folders are recognised.
func longName(path string) string {
	in, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	out := make([]uint16, 32768)
	got, err := windows.GetLongPathName(in, &out[0], uint32(len(out)))
	if err != nil || got == 0 || int(got) > len(out) {
		return path
	}
	return windows.UTF16ToString(out[:got])
}

func isNTFS(path string) bool {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return false
	}
	fs := make([]uint16, 64)
	err = windows.GetVolumeInformation(root, nil, 0, nil, nil, nil, &fs[0], uint32(len(fs)))
	return err == nil && windows.UTF16ToString(fs) == "NTFS"
}
