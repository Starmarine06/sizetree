// sizetree shows what is using your disks and lets you delete it.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Starmarine06/sizetree/internal/cache"
	"github.com/Starmarine06/sizetree/internal/gui"
	"github.com/Starmarine06/sizetree/internal/scan"
	"github.com/Starmarine06/sizetree/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sizetree:", err)
		os.Exit(1)
	}
}

func run() error {
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), "usage: sizetree [flags] [folder ...]\nWith no folder, every local drive is scanned.\n\n")
		flag.PrintDefaults()
	}
	printTree := flag.Bool("print", false, "print a tree and exit")
	asJSON := flag.Bool("json", false, "print the tree as JSON and exit")
	depth := flag.Int("depth", 2, "levels shown by -print and -json")
	top := flag.Int("top", 10, "items per folder shown by -print and -json (0 = all)")
	network := flag.Bool("network", false, "include network drives when scanning all")
	fresh := flag.Bool("fresh", false, "do not show the saved scan while scanning")
	terminal := flag.Bool("tui", false, "use the terminal interface instead of the window")
	flag.Parse()

	roots := flag.Args()
	if len(roots) == 0 {
		for _, d := range scan.Drives(*network) {
			roots = append(roots, d.Root)
		}
	}
	for i, r := range roots {
		if len(r) == 2 && r[1] == ':' { // "C:" means the current folder on C
			roots[i] = r + `\`
		}
	}
	// The tree is one large allocation burst, so collect less often.
	debug.SetGCPercent(200)

	if *printTree || *asJSON {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		prog := &scan.Progress{}
		start := time.Now()
		root, err := scan.Scan(ctx, roots, prog)
		if err != nil {
			return err
		}
		out := bufio.NewWriter(os.Stdout)
		defer out.Flush()
		if *asJSON {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			return enc.Encode(export(root, *depth, *top))
		}
		tree(out, root, "", "", *depth, *top)
		fmt.Fprintf(out, "\n%s files, %s folders, %s unreadable, %s\n",
			ui.Count(prog.Files.Load()), ui.Count(prog.Dirs.Load()), ui.Count(prog.Errors.Load()),
			time.Since(start).Round(time.Millisecond))
		return nil
	}

	file, err := cache.File(roots)
	if err != nil {
		file = "" // nowhere to keep a scan, carry on without
	}
	if !*terminal && gui.Available {
		ownConsole()
		return gui.Run(roots, file, !*fresh)
	}
	model := ui.New(roots)
	if file != "" {
		model = model.Cache(file, !*fresh)
	}
	final, err := tea.NewProgram(model, tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}
	if msg := final.(ui.Model).Err(); msg != "" && msg != "<nil>" {
		return fmt.Errorf("%s", msg)
	}
	if err := final.(ui.Model).Save(); err != nil {
		return fmt.Errorf("could not save the scan: %w", err)
	}
	return nil
}

func shown(n *scan.Node, top int) (kids []*scan.Node, hidden int) {
	kids = n.Sorted(scan.BySize)
	if top > 0 && len(kids) > top {
		return kids[:top], len(kids) - top
	}
	return kids, 0
}

func tree(w io.Writer, n *scan.Node, lead, childLead string, depth, top int) {
	name := ui.Clean(n.Name)
	if n.IsDir() && n.Flags&scan.Virtual == 0 && !strings.HasSuffix(name, string(filepath.Separator)) {
		name += string(filepath.Separator)
	}
	fmt.Fprintf(w, "%s%s  %s\n", lead, name, ui.Size(n.Size))
	if depth <= 0 {
		return
	}
	kids, hidden := shown(n, top)
	for i, c := range kids {
		if i == len(kids)-1 && hidden == 0 {
			tree(w, c, childLead+"└── ", childLead+"    ", depth-1, top)
		} else {
			tree(w, c, childLead+"├── ", childLead+"│   ", depth-1, top)
		}
	}
	if hidden > 0 {
		fmt.Fprintf(w, "%s└── … %d more\n", childLead, hidden)
	}
}

type entry struct {
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	Dir      bool    `json:"dir,omitempty"`
	Files    uint32  `json:"files,omitempty"`
	Children []entry `json:"children,omitempty"`
}

func export(n *scan.Node, depth, top int) entry {
	e := entry{Name: n.Name, Size: n.Size, Dir: n.IsDir(), Files: n.Files}
	if depth > 0 {
		kids, _ := shown(n, top)
		for _, c := range kids {
			e.Children = append(e.Children, export(c, depth-1, top))
		}
	}
	return e
}
