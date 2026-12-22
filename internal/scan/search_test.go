package scan

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func tree(name string, size int64, kids ...*Node) *Node {
	n := &Node{Name: name, Size: size}
	if len(kids) > 0 {
		n.Flags = Dir
		for _, c := range kids {
			c.Parent = n
			n.Children = append(n.Children, c)
			n.Size += c.Size
		}
	}
	return n
}

func TestSearch(t *testing.T) {
	now := time.Now()
	old := tree("Holiday.MP4", 3<<30)
	old.ModTime = filetime(now.AddDate(-2, 0, 0))
	root := tree("root", 0,
		tree("Games", 0, tree("Skyrim", 0, tree("textures.bsa", 2<<30), tree("save.dat", 10))),
		tree("Videos", 0, old, tree("clip.mp4", 5<<20)),
		tree("node_modules", 0, tree("skyrim.js", 99)),
		tree(".git", 0, tree("HEAD", 1)),
	)
	for query, want := range map[string]string{
		"skyrim":                 "Skyrim skyrim.js",
		"SKY -node":              "Skyrim",
		"games textures":         "textures.bsa",
		`games\skyrim`:           "Skyrim",
		"skyrmi -node":           "Skyrim", // swapped letters
		"textuers":               "textures.bsa",
		"holliday":               "Holiday.MP4",
		".mp4":                   "Holiday.MP4 clip.mp4",
		"*.bsa":                  "textures.bsa",
		"type:videos <1gb":       "clip.mp4",
		">1gb type:file":         "Holiday.MP4 textures.bsa",
		".mp4 older:1y":          "Holiday.MP4",
		"type:folder sky":        "Skyrim",
		".git":                   ".git",
		`"holiday.mp4"`:          "Holiday.MP4",
		"nothinglikethis":        "",
		">zzz":                   "",
		"type:game older:banana": "",
	} {
		res := Search(context.Background(), root, ParseQuery(query, now), 10)
		var names []string
		for _, n := range res.Nodes {
			names = append(names, n.Name)
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("%q: got %q, want %q", query, got, want)
		}
		if res.Count != len(names) {
			t.Errorf("%q: count %d", query, res.Count)
		}
	}
}

func TestSearchTotalsAndLimit(t *testing.T) {
	var files []*Node
	for i := range 1000 {
		files = append(files, tree("data", int64(i+1)))
	}
	root := tree("root", 0, tree("data", 0, files...))
	res := Search(context.Background(), root, ParseQuery("data", time.Now()), 3)
	// The folder and every file match; the files are only counted once.
	if res.Count != 1001 || res.Size != 500500 || len(res.Nodes) != 3 {
		t.Fatal(res.Count, res.Size, len(res.Nodes))
	}
	sizes := []int64{res.Nodes[0].Size, res.Nodes[1].Size, res.Nodes[2].Size}
	if !slices.Equal(sizes, []int64{500500, 1000, 999}) {
		t.Fatal(sizes)
	}
}
