// Package gui is the windowed interface.
package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Starmarine06/sizetree/internal/cache"
	"github.com/Starmarine06/sizetree/internal/remove"
	"github.com/Starmarine06/sizetree/internal/scan"
	"github.com/Starmarine06/sizetree/internal/ui"
)

// childLimit caps the rows listed under one folder. Items are sorted, so the
// ones left out are the least interesting.
const childLimit = 2000

// session is everything the window knows. It has no toolkit code, and every
// method runs on one goroutine: background work reports back through post.
type session struct {
	roots     []string
	cacheFile string // empty to keep nothing
	showSaved bool
	post      func(func())
	changed   func() // the tree or status is different

	root     *scan.Node
	scanned  time.Time // when root was read
	stale    bool      // root came from disk and is not yet re-read
	prog     *scan.Progress
	cancel   context.CancelFunc
	started  time.Time
	scanning bool
	dirty    bool // root differs from the saved copy

	held    bool   // a dialog is open or a delete is running: do not swap trees
	pending func() // the swap waiting for that

	marked  map[string]bool
	removed []string // deleted while the tree was stale
	status  string
	failed  []string
	sortKey scan.SortKey

	result    scan.Result // what the last search found
	searching bool
	searched  func() // result is different
	halt      func() // stops the search that is running
	latest    int    // numbers the searches, so old ones are ignored

	index map[string]*scan.Node // path to node, filled as folders are listed
	kids  map[string][]string   // sorted child paths per folder
}

func newSession(roots []string, cacheFile string, showSaved bool) *session {
	s := &session{roots: roots, cacheFile: cacheFile, showSaved: showSaved,
		marked: map[string]bool{}, post: func(f func()) { f() }, changed: func() {},
		searched: func() {}, halt: func() {}}
	s.reset()
	return s
}

func (s *session) reset() {
	s.index, s.kids = map[string]*scan.Node{}, map[string][]string{}
}

// search looks for text in the background after a pause, so that typing does
// not start a search for every letter. It replaces any search still going.
func (s *session) search(text string, pause time.Duration) {
	s.stopSearch()
	if s.root == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.halt = func() {
		cancel()
		<-done
	}
	s.searching = true
	root, id := s.root, s.latest
	go func() {
		var res scan.Result
		select {
		case <-ctx.Done():
		case <-time.After(pause):
			res = scan.Search(ctx, root, scan.ParseQuery(text, time.Now()), listLimit)
		}
		stopped := ctx.Err() != nil
		close(done)
		if stopped {
			return
		}
		s.post(func() {
			if id != s.latest {
				return
			}
			s.result, s.searching = res, false
			s.searched()
		})
	}()
}

// stopSearch ends the running search and waits for it, after which the tree may
// be changed.
func (s *session) stopSearch() {
	s.latest++
	s.searching = false
	s.halt()
	s.halt = func() {}
}

func (s *session) start() {
	if s.cacheFile != "" && s.showSaved {
		go func() {
			node, at, err := cache.Load(s.cacheFile)
			s.post(func() {
				if err != nil || s.root != nil || !s.scanning {
					return
				}
				s.root, s.scanned, s.stale = node, at, true
				s.reset()
				s.changed()
			})
		}()
	}
	s.refresh()
}

// refresh reads everything again while the current tree stays usable.
func (s *session) refresh() {
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	prog := &scan.Progress{}
	s.cancel, s.prog, s.started, s.scanning = cancel, prog, time.Now(), true
	s.pending = nil
	roots := s.roots
	go func() {
		node, err := scan.Scan(ctx, roots, prog)
		s.post(func() {
			if prog != s.prog {
				return // replaced by a newer scan
			}
			finish := func() { s.finish(node, err) }
			if s.held {
				s.pending = finish
				return
			}
			finish()
		})
	}()
	s.changed()
}

// release lets a waiting scan result in.
func (s *session) release() {
	s.held = false
	if f := s.pending; f != nil {
		s.pending = nil
		f()
	}
}

func (s *session) finish(node *scan.Node, err error) {
	s.scanning = false
	if err != nil {
		s.status = "Scan failed: " + err.Error()
		s.changed()
		return
	}
	// Things deleted while the scan ran may still be in its result.
	for _, p := range s.removed {
		if n := scan.Find(node, p); n != nil && !remove.Exists(p) {
			n.Detach()
		}
	}
	s.removed = nil
	s.root, s.stale, s.scanned, s.failed = node, false, time.Now(), s.prog.Failed()
	s.reset()
	for p := range s.marked {
		if s.node(p) == nil {
			delete(s.marked, p)
		}
	}
	s.status = fmt.Sprintf("Scanned %s files and %s folders in %s", ui.Count(s.prog.Files.Load()),
		ui.Count(s.prog.Dirs.Load()), time.Since(s.started).Round(10*time.Millisecond))
	if n := s.prog.Errors.Load(); n > 0 {
		s.status += fmt.Sprintf(" · %s folders could not be read", ui.Count(n))
	}
	s.dirty = true
	s.save()
	s.changed()
}

func (s *session) save() {
	if s.cacheFile == "" || s.root == nil || !s.dirty {
		return
	}
	if err := cache.Save(s.cacheFile, s.root, s.scanned); err != nil {
		s.status = "Could not save the scan: " + err.Error()
		return
	}
	s.dirty = false
}

func (s *session) close() {
	s.stopSearch()
	if s.cancel != nil {
		s.cancel()
	}
	s.save()
}

// summary is the status line.
func (s *session) summary() string {
	var parts []string
	if s.stale {
		parts = append(parts, "Showing the scan from "+s.scanned.Format("2 Jan 15:04"))
	}
	if s.scanning {
		parts = append(parts, fmt.Sprintf("Scanning: %s files, %s", ui.Count(s.prog.Files.Load()), ui.Size(s.prog.Bytes.Load())))
	}
	if s.status != "" {
		parts = append(parts, s.status)
	}
	if len(s.marked) > 0 {
		var total int64
		for _, n := range s.selection("") {
			total += n.Size
		}
		parts = append(parts, fmt.Sprintf("%d ticked, %s", len(s.marked), ui.Size(total)))
	}
	return strings.Join(parts, "  ·  ")
}

// node returns the node with this path, or nil.
func (s *session) node(path string) *scan.Node {
	if n := s.index[path]; n != nil {
		return n
	}
	if s.root == nil || path == "" {
		return nil
	}
	n := scan.Find(s.root, path)
	if n != nil {
		s.index[path] = n
	}
	return n
}

// children lists the paths under a folder. "" is the top of the window.
func (s *session) children(path string) []string {
	if s.root == nil {
		return nil
	}
	if ids, ok := s.kids[path]; ok {
		return ids
	}
	var list []*scan.Node
	if path == "" {
		list = []*scan.Node{s.root}
		if s.root.Flags&scan.Virtual != 0 {
			list = s.root.Sorted(s.sortKey)
		}
	} else if n := s.node(path); n != nil {
		list = n.Sorted(s.sortKey)
	}
	list = list[:min(len(list), childLimit)]
	ids := make([]string, len(list))
	for i, c := range list {
		ids[i] = c.Path()
		s.index[ids[i]] = c
	}
	s.kids[path] = ids
	return ids
}

func (s *session) sortBy(key scan.SortKey) {
	s.sortKey = key
	s.kids = map[string][]string{}
	s.changed()
}

// share is how much of its parent a node takes, from 0 to 1.
func (s *session) share(n *scan.Node) float64 {
	whole := n.Size
	if n.Parent != nil {
		whole = n.Parent.Size
	}
	if whole <= 0 {
		return 0
	}
	return float64(n.Size) / float64(whole)
}

func (s *session) mark(path string, on bool) {
	if on {
		s.marked[path] = true
	} else {
		delete(s.marked, path)
	}
}

// selection is the ticked items, or current when nothing is ticked, without
// anything already covered by a selected parent. Largest first.
func (s *session) selection(current string) []*scan.Node {
	var picked []*scan.Node
	if len(s.marked) == 0 {
		if n := s.node(current); n != nil {
			picked = append(picked, n)
		}
		return picked
	}
	chosen := map[*scan.Node]bool{}
	for p := range s.marked {
		if n := s.node(p); n != nil {
			chosen[n] = true
		}
	}
	for n := range chosen {
		covered := false
		for p := n.Parent; p != nil; p = p.Parent {
			covered = covered || chosen[p]
		}
		if !covered {
			picked = append(picked, n)
		}
	}
	slices.SortFunc(picked, func(a, b *scan.Node) int { return int(min(1, max(-1, b.Size-a.Size))) })
	return picked
}

// request is a delete waiting to be confirmed.
type request struct {
	paths     []string
	sizes     []int64
	warnings  []string // per path, often empty
	refused   []string
	total     int64
	permanent bool
}

// ask checks what may be deleted. The reason is set when nothing may.
func (s *session) ask(current string, permanent bool) (request, string) {
	req := request{permanent: permanent}
	if permanent && s.stale {
		return req, "Permanent delete waits for the fresh scan. Moving to the " + remove.BinName + " works now."
	}
	for _, n := range s.selection(current) {
		path := n.Path()
		var err error
		if n == s.root || n.Parent == nil || n.Parent.Flags&scan.Virtual != 0 {
			err = fmt.Errorf("this is a folder or drive being scanned")
		} else {
			err = remove.Check(path)
		}
		if err != nil {
			req.refused = append(req.refused, fmt.Sprintf("%s: %v", ui.Clean(path), err))
			continue
		}
		req.paths = append(req.paths, path)
		req.sizes = append(req.sizes, n.Size)
		req.warnings = append(req.warnings, remove.Warning(path))
		req.total += n.Size
	}
	if len(req.paths) == 0 {
		if len(req.refused) > 0 {
			return req, req.refused[0]
		}
		return req, "Select or tick something first."
	}
	return req, ""
}

// delete carries out a confirmed request in the background.
func (s *session) delete(req request) {
	s.held = true
	s.status = "Deleting…"
	s.changed()
	del := remove.Recycle
	if req.permanent {
		del = remove.Permanent
	}
	go func() {
		var gone, errs []string
		partial := false
		for _, p := range req.paths {
			err := del(p)
			switch {
			case !remove.Exists(p):
				gone = append(gone, p)
			case req.permanent:
				partial = true
			}
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", ui.Clean(p), err))
			}
		}
		s.post(func() { s.deleted(req, gone, errs, partial) })
	}()
}

func (s *session) deleted(req request, gone, errs []string, partial bool) {
	var freed int64
	s.stopSearch() // it reads the tree this is about to change
	for _, p := range gone {
		if s.stale || s.scanning {
			s.removed = append(s.removed, p)
		}
		delete(s.marked, p)
		for m := range s.marked {
			if n := s.node(m); n != nil && s.node(p) != nil && n.Within(s.node(p)) {
				delete(s.marked, m)
			}
		}
		if n := s.node(p); n != nil {
			freed += n.Size
			n.Detach()
			s.dirty = true
		}
		delete(s.index, p)
	}
	s.reset()
	if req.permanent {
		s.status = fmt.Sprintf("Permanently deleted %d item(s), %s", len(gone), ui.Size(freed))
	} else {
		s.status = fmt.Sprintf("Moved %d item(s), %s, to the %s. Empty it to free the space", len(gone), ui.Size(freed), remove.BinName)
	}
	if len(errs) > 0 {
		s.status = fmt.Sprintf("%d failed. %s", len(errs), errs[0])
	}
	s.release()
	// A half deleted folder has new contents, so read everything again.
	if partial {
		s.refresh()
		return
	}
	s.changed()
}
