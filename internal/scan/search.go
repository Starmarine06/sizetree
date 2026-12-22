package scan

import (
	"cmp"
	"context"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// SearchHelp explains what ParseQuery understands.
const SearchHelp = `words            all must appear in the name or the folders above it
"two words"      an exact phrase
-temp            leave out names containing temp, and all inside them
.mp4  ext:iso    by extension
type:video       video image audio archive game document code program folder file
>1gb  <10mb      by size
older:1y         not changed for a year (d, w, m, y)
newer:7d         changed in the last week`

// Query is a parsed search. The zero value matches every file.
type Query struct {
	words, exclude []string // lower case
	exts           []string
	types          []Category
	folders, files bool  // only that sort of thing
	min, max       int64 // bytes, max 0 is no limit
	before, after  int64 // Windows FILETIME, 0 is no limit
}

const maxWords = 32

// ParseQuery reads a search line. Anything it does not recognise as a filter is
// searched for as a word.
func ParseQuery(text string, now time.Time) Query {
	var q Query
	for _, t := range tokens(text) {
		low := strings.ToLower(t.text)
		if !t.quoted && q.filter(low, now) {
			continue
		}
		if !t.quoted && len(low) > 1 && low[0] == '-' {
			q.exclude = append(q.exclude, low[1:])
			continue
		}
		// A typed path is a list of words.
		for _, w := range strings.FieldsFunc(low, func(r rune) bool { return r == '/' || r == '\\' }) {
			if len(q.words) < maxWords {
				q.words = append(q.words, w)
			}
		}
	}
	return q
}

type token struct {
	text   string
	quoted bool
}

func tokens(s string) []token {
	var out []token
	for i, part := range strings.Split(s, `"`) {
		if i%2 == 1 {
			if part != "" {
				out = append(out, token{part, true})
			}
			continue
		}
		for _, f := range strings.Fields(part) {
			out = append(out, token{text: f})
		}
	}
	return out
}

func (q *Query) filter(t string, now time.Time) bool {
	if rest, ok := strings.CutPrefix(strings.TrimPrefix(t, "size"), ">"); ok {
		n, ok := parseSize(rest)
		if ok {
			q.min = n
		}
		return ok
	}
	if rest, ok := strings.CutPrefix(strings.TrimPrefix(t, "size"), "<"); ok {
		n, ok := parseSize(rest)
		if ok {
			q.max = n
		}
		return ok
	}
	if rest, ok := strings.CutPrefix(t, "*."); ok && rest != "" {
		q.exts = append(q.exts, rest)
		return true
	}
	// A bare ".mp4" is an extension; a bare ".git" is a name.
	if rest, ok := strings.CutPrefix(t, "."); ok && extensions[rest] != Other {
		q.exts = append(q.exts, rest)
		return true
	}
	key, value, ok := strings.Cut(t, ":")
	if !ok || value == "" {
		return false
	}
	switch key {
	case "ext":
		q.exts = append(q.exts, strings.TrimPrefix(value, "."))
	case "type", "kind":
		value = strings.TrimSuffix(value, "s")
		switch value {
		case "folder", "dir":
			q.folders = true
		case "file":
			q.files = true
		default:
			i := slices.Index(categoryNames[:], value)
			if i < 0 {
				return false
			}
			q.types = append(q.types, Category(i))
		}
	case "older", "newer":
		age, ok := parseAge(value)
		if !ok {
			return false
		}
		at := filetime(now.Add(-age))
		if key == "older" {
			q.before = at
		} else {
			q.after = at
		}
	default:
		return false
	}
	return true
}

func parseSize(s string) (int64, bool) {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "="), "b")
	unit := 1.0
	if n := len(s); n > 0 {
		if i := strings.IndexByte("kmgt", s[n-1]); i >= 0 {
			unit, s = math.Pow(1024, float64(i+1)), s[:n-1]
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !(v >= 0 && v*unit < math.MaxInt64) {
		return 0, false
	}
	return int64(v * unit), true
}

func parseAge(s string) (time.Duration, bool) {
	if len(s) < 2 {
		return 0, false
	}
	days := map[byte]int{'d': 1, 'w': 7, 'm': 30, 'y': 365}[s[len(s)-1]]
	n, err := strconv.Atoi(s[:len(s)-1])
	if days == 0 || err != nil || n < 0 || n > 100000/days {
		return 0, false
	}
	return time.Duration(n*days) * 24 * time.Hour, true
}

func filetime(t time.Time) int64 { return (t.Unix() + 11644473600) * 10_000_000 }

// Result is what a search found.
type Result struct {
	Nodes []*Node // the biggest matches
	Count int     // all matches
	Size  int64   // their total, nothing counted twice
	Close bool    // nothing matched exactly, these are near spellings
}

// Search looks through everything under root and returns up to limit matches,
// biggest first. The tree must not change while it runs. Misspelt words are
// tried only when the exact ones find nothing.
func Search(ctx context.Context, root *Node, q Query, limit int) Result {
	var stop atomic.Bool
	defer context.AfterFunc(ctx, func() { stop.Store(true) })()

	res := search(root, &q, limit, false, &stop)
	if res.Count == 0 && slices.ContainsFunc(q.words, long) && !stop.Load() {
		res = search(root, &q, limit, true, &stop)
		res.Close = res.Count > 0
	}
	return res
}

// Largest returns up to limit matches for the search line, biggest first.
func Largest(root *Node, limit int, query string) []*Node {
	return Search(context.Background(), root, ParseQuery(query, time.Now()), limit).Nodes
}

// long reports whether a word is long enough to forgive a typo in.
func long(w string) bool { return utf8.RuneCountInString(w) >= 4 && len(w) < 60 }

type searcher struct {
	q     *Query
	limit int
	close bool
	stop  *atomic.Bool
	found []*Node
	count int
	size  int64
}

// task is a folder still to be looked through.
type task struct {
	node   *Node
	seen   uint64 // words matched by this folder or one above it
	inside bool   // already counted as part of a match
}

func search(root *Node, q *Query, limit int, near bool, stop *atomic.Bool) Result {
	main := &searcher{q: q, limit: limit, close: near, stop: stop}
	start := task{node: root}
	if root.Flags&Virtual == 0 {
		start.seen = main.matched(root.Name)
	}
	// Split the top of the tree until there is enough to share out.
	queue := []task{start}
	for len(queue) > 0 && len(queue) < 8*runtime.NumCPU() && !stop.Load() {
		next := queue[0]
		queue = queue[1:]
		main.folder(next, func(t task) { queue = append(queue, t) })
	}

	workers := make([]*searcher, runtime.NumCPU())
	var wg sync.WaitGroup
	var at atomic.Int64
	for i := range workers {
		w := &searcher{q: q, limit: limit, close: near, stop: stop}
		workers[i] = w
		wg.Add(1)
		go func() {
			defer wg.Done()
			var walk func(task)
			walk = func(t task) { w.folder(t, walk) }
			for j := at.Add(1) - 1; j < int64(len(queue)); j = at.Add(1) - 1 {
				walk(queue[j])
			}
		}()
	}
	wg.Wait()

	for _, w := range workers {
		main.found = append(main.found, w.found...)
		main.count += w.count
		main.size += w.size
	}
	main.trim()
	return Result{Nodes: main.found, Count: main.count, Size: main.size}
}

// folder checks the children of one folder and passes its subfolders to next.
func (s *searcher) folder(t task, next func(task)) {
	if s.stop.Load() {
		return
	}
	for _, c := range t.node.Children {
		if s.excluded(c.Name) {
			continue
		}
		var own uint64
		if len(s.q.words) > 0 {
			own = s.matched(c.Name)
		}
		seen, inside := t.seen|own, t.inside
		// Drives are where the search happens, never a result.
		if t.node.Flags&Virtual == 0 && s.matches(c, own, seen) {
			s.count++
			if !inside {
				s.size += c.Size
				inside = true
			}
			s.found = append(s.found, c)
			if len(s.found) >= 4*s.limit {
				s.trim()
			}
		}
		if len(c.Children) > 0 {
			next(task{c, seen, inside})
		}
	}
}

func (s *searcher) trim() {
	slices.SortFunc(s.found, func(a, b *Node) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.Name, b.Name))
	})
	s.found = s.found[:min(len(s.found), s.limit)]
}

// matched gives a bit for every word the name contains.
func (s *searcher) matched(name string) (bits uint64) {
	if len(s.q.words) == 0 {
		return 0
	}
	low := ""
	for i, w := range s.q.words {
		ok := false
		if s.close && long(w) {
			if low == "" {
				low = strings.ToLower(name)
			}
			ok = near(low, w)
		} else {
			ok = containsFold(name, w)
		}
		if ok {
			bits |= 1 << i
		}
	}
	return bits
}

func (s *searcher) excluded(name string) bool {
	for _, w := range s.q.exclude {
		if containsFold(name, w) {
			return true
		}
	}
	return false
}

func (s *searcher) matches(n *Node, own, seen uint64) bool {
	q := s.q
	// Every word somewhere on the path, at least one in the name itself.
	if len(q.words) > 0 && (own == 0 || seen != 1<<len(q.words)-1) {
		return false
	}
	if n.IsDir() {
		// Without words or type:folder a search is about files.
		if q.files || len(q.exts) > 0 || len(q.types) > 0 || (!q.folders && len(q.words) == 0) {
			return false
		}
	} else {
		if q.folders {
			return false
		}
		if len(q.exts) > 0 && !slices.Contains(q.exts, extension(n.Name)) {
			return false
		}
		if len(q.types) > 0 && !slices.Contains(q.types, CategoryOf(n.Name)) {
			return false
		}
	}
	if n.Size < q.min || (q.max > 0 && n.Size > q.max) {
		return false
	}
	if q.before != 0 && (n.ModTime == 0 || n.ModTime > q.before) {
		return false
	}
	return q.after == 0 || n.ModTime >= q.after
}

// containsFold reports whether s contains the lower case sub, ignoring case,
// without allocating for plain ASCII names.
func containsFold(s, sub string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return strings.Contains(strings.ToLower(s), sub)
		}
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		j := 0
		for ; j < len(sub); j++ {
			c := s[i+j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != sub[j] {
				break
			}
		}
		if j == len(sub) {
			return true
		}
	}
	return false
}

// near reports whether s holds word with at most one typo: a wrong, missing or
// extra byte, or two neighbours swapped.
func near(s, word string) bool {
	// Bit i of exact is set when word[:i+1] ends here, of typo when it does
	// with one mistake.
	var masks [256]uint64
	for i := 0; i < len(word); i++ {
		masks[word[i]] |= 1 << i
	}
	last := uint64(1) << (len(word) - 1)
	var exact uint64
	typo := uint64(0)
	for i := 0; i < len(s); i++ {
		m := masks[s[i]]
		before := exact
		exact = (before<<1 | 1) & m
		typo = (typo<<1|1)&m | // carry on after the mistake
			(before<<1 | 1) | // wrong byte
			before | // extra byte
			(exact<<1 | 1) // missing byte
		if typo&last != 0 {
			return true
		}
	}
	for i := 0; i+1 < len(word); i++ {
		if strings.Contains(s, word[:i]+word[i+1:i+2]+word[i:i+1]+word[i+2:]) {
			return true
		}
	}
	return false
}
