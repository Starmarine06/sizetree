// Package cache keeps the last scan on disk so it can be shown at once next time.
package cache

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Starmarine06/sizetree/internal/scan"
)

// magic changes whenever the format does, so old files are ignored.
const magic = "SZT1"

const (
	maxName  = 1 << 17
	maxDepth = 1 << 14
)

var errCorrupt = errors.New("saved scan is damaged")

// File returns where the scan of these roots is kept.
func File(roots []string) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	key := sha256.New()
	for _, r := range roots {
		abs, err := filepath.Abs(r)
		if err != nil {
			return "", err
		}
		io.WriteString(key, strings.ToLower(abs)+"\x00")
	}
	return filepath.Join(dir, "sizetree", fmt.Sprintf("%x.szt", key.Sum(nil)[:8])), nil
}

// Save writes the tree and the time it was scanned. The old file stays in place
// until the new one is complete.
func Save(file string, root *scan.Node, scanned time.Time) (err error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		tmp.Close()
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()

	w := bufio.NewWriterSize(tmp, 1<<20)
	var num [binary.MaxVarintLen64]byte
	put := func(v uint64) { w.Write(num[:binary.PutUvarint(num[:], v)]) }
	var node func(*scan.Node)
	node = func(n *scan.Node) {
		put(uint64(len(n.Name)))
		w.WriteString(n.Name)
		w.WriteByte(byte(n.Flags))
		put(uint64(n.Size))
		put(uint64(n.Logical))
		put(uint64(n.ModTime))
		put(uint64(len(n.Children)))
		for _, c := range n.Children {
			node(c)
		}
	}
	w.WriteString(magic)
	put(uint64(scanned.Unix()))
	node(root)
	if err := w.Flush(); err != nil { // reports any earlier write error too
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// Load reads a saved tree.
func Load(file string) (*scan.Node, time.Time, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)

	head := make([]byte, len(magic))
	if _, err := io.ReadFull(r, head); err != nil || string(head) != magic {
		return nil, time.Time{}, errCorrupt
	}
	var bad error
	get := func() uint64 {
		v, err := binary.ReadUvarint(r)
		if err != nil {
			bad = errCorrupt
		}
		return v
	}
	scanned := time.Unix(int64(get()), 0)
	name := make([]byte, 0, 512)

	var node func(parent *scan.Node, depth int) *scan.Node
	node = func(parent *scan.Node, depth int) *scan.Node {
		length := get()
		if bad != nil || length > maxName || depth > maxDepth {
			bad = errCorrupt
			return nil
		}
		if int(length) > cap(name) {
			name = make([]byte, length)
		}
		name = name[:length]
		if _, err := io.ReadFull(r, name); err != nil {
			bad = errCorrupt
			return nil
		}
		flags, err := r.ReadByte()
		if err != nil {
			bad = errCorrupt
			return nil
		}
		n := &scan.Node{Name: string(name), Parent: parent, Flags: scan.Flags(flags)}
		n.Size, n.Logical, n.ModTime = int64(get()), int64(get()), int64(get())
		// Names below a drive or scan root are single path parts. Anything else
		// could point a delete somewhere unexpected.
		if parent != nil && (n.Flags&scan.Virtual != 0 || parent.Flags&scan.Virtual == 0 &&
			(n.Name == "" || n.Name == "." || n.Name == ".." || strings.ContainsRune(n.Name, '/') || strings.ContainsRune(n.Name, filepath.Separator))) {
			bad = errCorrupt
		}
		count := get()
		if count > 0 {
			// Not trusted for the allocation size.
			n.Children = make([]*scan.Node, 0, min(count, 4096))
		}
		for range count {
			c := node(n, depth+1)
			if bad != nil {
				return nil
			}
			n.Children = append(n.Children, c)
			n.Files += c.Files
			n.Dirs += c.Dirs
			if c.IsDir() {
				n.Dirs++
			} else {
				n.Files++
			}
		}
		return n
	}
	root := node(nil, 0)
	if bad != nil {
		return nil, time.Time{}, bad
	}
	return root, scanned, nil
}
