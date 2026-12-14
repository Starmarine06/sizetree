// Package scan builds an in-memory size tree of one or more folders.
package scan

import (
	"cmp"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Flags describe what a node is.
type Flags uint8

const (
	Dir      Flags = 1 << iota
	Link           // junction or symlink, never followed
	Denied         // could not be read completely
	Cloud          // cloud-only placeholder, takes no local space
	Hardlink       // extra name of a file already counted elsewhere
	Virtual        // the "This PC" node that groups drives
	Mount          // another drive mounted here, listed on its own
)

// Node is one file or folder. Folder sizes include everything below them.
type Node struct {
	Name     string
	Parent   *Node
	Children []*Node
	Size     int64 // bytes on disk
	Logical  int64 // file length
	ModTime  int64 // Windows FILETIME
	Files    uint32
	Dirs     uint32
	Flags    Flags
}

func (n *Node) IsDir() bool { return n.Flags&Dir != 0 }

// Path returns the full path. The virtual root has none.
func (n *Node) Path() string {
	if n.Flags&Virtual != 0 {
		return ""
	}
	if n.Parent == nil || n.Parent.Flags&Virtual != 0 {
		return n.Name
	}
	return filepath.Join(n.Parent.Path(), n.Name)
}

// Within reports whether n is a descendant of a.
func (n *Node) Within(a *Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p == a {
			return true
		}
	}
	return false
}

func (n *Node) counts() (files, dirs int64) {
	files, dirs = int64(n.Files), int64(n.Dirs)
	switch {
	case n.Flags&Virtual != 0:
	case n.IsDir():
		dirs++
	default:
		files++
	}
	return
}

func (n *Node) adjust(size, logical, files, dirs int64) {
	for p := n; p != nil; p = p.Parent {
		p.Size += size
		p.Logical += logical
		p.Files = uint32(int64(p.Files) + files)
		p.Dirs = uint32(int64(p.Dirs) + dirs)
	}
}

// Detach removes n from its parent and updates every total above it.
func (n *Node) Detach() {
	p := n.Parent
	if p == nil {
		return
	}
	i := slices.Index(p.Children, n)
	if i < 0 {
		return
	}
	p.Children = slices.Delete(p.Children, i, i+1)
	f, d := n.counts()
	p.adjust(-n.Size, -n.Logical, -f, -d)
}

// Replace puts a freshly scanned node where old was.
func Replace(old, fresh *Node) {
	p := old.Parent
	if p == nil {
		return
	}
	i := slices.Index(p.Children, old)
	if i < 0 {
		return
	}
	fresh.Name, fresh.Parent = old.Name, p
	p.Children[i] = fresh
	of, od := old.counts()
	nf, nd := fresh.counts()
	p.adjust(fresh.Size-old.Size, fresh.Logical-old.Logical, nf-of, nd-od)
}

// Find returns the node at path, as given by Node.Path.
func Find(root *Node, path string) *Node {
	tops := []*Node{root}
	if root.Flags&Virtual != 0 {
		if path == "" {
			return root
		}
		tops = root.Children
	}
	// With nested mounts several tops match, and the longest one owns the path.
	var best *Node
	for _, top := range tops {
		if samePath(path, top.Name) {
			return top
		}
		prefix := strings.TrimSuffix(top.Name, separator) + separator
		if len(path) > len(prefix) && samePath(path[:len(prefix)], prefix) &&
			(best == nil || len(top.Name) > len(best.Name)) {
			best = top
		}
	}
	if best == nil {
		return nil
	}
	n := best
	prefix := strings.TrimSuffix(best.Name, separator) + separator
parts:
	for _, part := range strings.Split(path[len(prefix):], separator) {
		for _, c := range n.Children {
			if c.Name == part {
				n = c
				continue parts
			}
		}
		return nil
	}
	return n
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// SortKey selects the order of children.
type SortKey int

const (
	BySize SortKey = iota
	ByName
	ByCount
	ByDate
)

func (k SortKey) String() string {
	return [...]string{"size", "name", "items", "newest"}[k]
}

// Sorted returns the children in the requested order.
func (n *Node) Sorted(key SortKey) []*Node {
	out := slices.Clone(n.Children)
	slices.SortFunc(out, func(a, b *Node) int {
		var c int
		switch key {
		case BySize:
			c = cmp.Compare(b.Size, a.Size)
		case ByCount:
			c = cmp.Compare(b.Files+b.Dirs, a.Files+a.Dirs)
		case ByDate:
			c = cmp.Compare(b.ModTime, a.ModTime)
		}
		if c == 0 {
			c = cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		return c
	})
	return out
}

// Largest returns up to limit files under root, biggest first. A non-empty
// query also includes folders and keeps only names containing it.
func Largest(root *Node, limit int, query string) []*Node {
	query = strings.ToLower(query)
	var found []*Node
	bigger := func(a, b *Node) int { return cmp.Compare(b.Size, a.Size) }
	trim := func() {
		slices.SortFunc(found, bigger)
		if len(found) > limit {
			found = found[:limit]
		}
	}
	var walk func(*Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			match := !c.IsDir()
			if query != "" {
				match = strings.Contains(strings.ToLower(c.Name), query)
			}
			if match {
				found = append(found, c)
				if len(found) >= limit*4 {
					trim()
				}
			}
			walk(c)
		}
	}
	walk(root)
	trim()
	return found
}
