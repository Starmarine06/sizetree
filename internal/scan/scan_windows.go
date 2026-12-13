package scan

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// Progress is updated while a scan runs and is safe to read at any time.
type Progress struct {
	Files, Dirs, Errors atomic.Int64
	Bytes               atomic.Int64
	current             atomic.Pointer[string]

	mu     sync.Mutex
	failed []string
}

const maxFailed = 500

func (p *Progress) Current() string {
	if s := p.current.Load(); s != nil {
		return *s
	}
	return ""
}

// Failed lists folders that could not be read (first 500).
func (p *Progress) Failed() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.failed)
}

func (p *Progress) fail(path string, err error) {
	p.Errors.Add(1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.failed) < maxFailed {
		p.failed = append(p.failed, path+": "+err.Error())
	}
}

const shards = 64

type idSet struct {
	mu [shards]sync.Mutex
	m  [shards]map[uint64]struct{}
}

// seen records id and reports whether it was already there.
func (s *idSet) seen(id uint64) bool {
	i := id % shards
	s.mu[i].Lock()
	defer s.mu[i].Unlock()
	if s.m[i] == nil {
		s.m[i] = make(map[uint64]struct{})
	}
	if _, ok := s.m[i][id]; ok {
		return true
	}
	s.m[i][id] = struct{}{}
	return false
}

type scanner struct {
	ctx  context.Context
	prog *Progress
	sem  chan struct{}
	ids  *idSet // nil when the volume has no stable file IDs
}

var buffers = sync.Pool{New: func() any { b := make([]byte, 64<<10); return &b }}

// Scan reads every root in parallel. With more than one root the result is a
// virtual node holding one child per root.
func Scan(ctx context.Context, roots []string, prog *Progress) (*Node, error) {
	if len(roots) == 0 {
		return nil, errors.New("nothing to scan")
	}
	sem := make(chan struct{}, max(8, runtime.NumCPU()*2))
	nodes := make([]*Node, len(roots))
	var wg sync.WaitGroup
	for i, root := range roots {
		abs, err := filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		abs = longName(abs)
		info, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New(abs + " is not a folder")
		}
		s := &scanner{ctx: ctx, prog: prog, sem: sem}
		if isNTFS(abs) {
			s.ids = &idSet{}
		}
		nodes[i] = &Node{Name: abs, Flags: Dir, ModTime: info.ModTime().UnixNano()/100 + 116444736000000000}
		wg.Add(1)
		go func(n *Node) {
			defer wg.Done()
			s.walk(n, n.Name)
		}(nodes[i])
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(nodes) == 1 {
		return nodes[0], nil
	}
	top := &Node{Name: "This PC", Flags: Dir | Virtual, Children: nodes}
	for _, n := range nodes {
		n.Parent = top
		f, d := n.counts()
		top.Size += n.Size
		top.Logical += n.Logical
		top.Files += uint32(f)
		top.Dirs += uint32(d)
	}
	return top, nil
}

// walk fills n, running subfolders in other goroutines when a slot is free and
// inline otherwise, so it can never deadlock.
func (s *scanner) walk(n *Node, path string) {
	if s.ctx.Err() != nil {
		return
	}
	s.prog.current.Store(&path)
	s.list(n, path)

	var wg sync.WaitGroup
	for _, c := range n.Children {
		if !c.IsDir() || c.Flags&Link != 0 {
			continue
		}
		sub := join(path, c.Name)
		select {
		case s.sem <- struct{}{}:
			wg.Add(1)
			go func() {
				defer func() { <-s.sem; wg.Done() }()
				s.walk(c, sub)
			}()
		default:
			s.walk(c, sub)
		}
	}
	wg.Wait()

	for _, c := range n.Children {
		f, d := c.counts()
		n.Size += c.Size
		n.Logical += c.Logical
		n.Files += uint32(f)
		n.Dirs += uint32(d)
	}
}

func join(dir, name string) string {
	if strings.HasSuffix(dir, `\`) {
		return dir + name
	}
	return dir + `\` + name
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

func (s *scanner) failNode(n *Node, path string, err error) {
	n.Flags |= Denied
	s.prog.fail(path, err)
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
