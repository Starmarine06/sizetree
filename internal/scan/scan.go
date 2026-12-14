package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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

// Current is the folder being read.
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

// idSet remembers file IDs so hard links are counted once.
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
	dev  uint64 // the device being scanned (not used on Windows)
}

func (s *scanner) failNode(n *Node, path string, err error) {
	n.Flags |= Denied
	s.prog.fail(path, err)
}

// fileTime converts to the Windows FILETIME unit that Node.ModTime uses.
func fileTime(t time.Time) int64 { return t.UnixNano()/100 + 116444736000000000 }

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
		abs = canonical(abs)
		info, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New(abs + " is not a folder")
		}
		s := &scanner{ctx: ctx, prog: prog, sem: sem}
		s.prepare(abs)
		nodes[i] = &Node{Name: abs, Flags: Dir, ModTime: fileTime(info.ModTime())}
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
		if !c.IsDir() || c.Flags&(Link|Mount) != 0 {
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

const separator = string(filepath.Separator)

func join(dir, name string) string {
	if strings.HasSuffix(dir, separator) {
		return dir + name
	}
	return dir + separator + name
}
