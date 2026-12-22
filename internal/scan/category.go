package scan

import "strings"

// Category is the broad kind of a file, taken from its extension.
type Category int

const (
	Other Category = iota
	Video
	Image
	Audio
	Archive
	Game
	Document
	Code
	Program
	Categories // how many there are
)

var categoryNames = [Categories]string{"other", "video", "image", "audio", "archive", "game", "document", "code", "program"}

func (c Category) String() string { return categoryNames[c] }

var extensions = func() map[string]Category {
	m := map[string]Category{}
	for c, list := range map[Category]string{
		Video:    "mp4 mkv avi mov wmv webm flv m4v mpg mpeg m2ts bik bk2",
		Image:    "jpg jpeg png gif bmp webp tif tiff heic raw cr2 nef psd svg ico dds tga exr hdr kra",
		Audio:    "mp3 wav flac ogg m4a aac wma opus aiff mid midi bnk wem fsb",
		Archive:  "zip rar 7z tar gz bz2 xz zst cab iso img dmg wim esd vhd vhdx vmdk vdi qcow2",
		Game:     "pak vpk wad bsp ucas utoc uasset umap assets resource ress bundle unity3d upk forge rpf big pck obb gcf ba2 bsa esm rofl",
		Document: "pdf doc docx xls xlsx ppt pptx odt ods odp txt md rtf csv epub",
		Code:     "go c h cpp hpp cc cs java kt py js jsx ts tsx rs rb php swift sh ps1 bat lua gd json xml yaml yml toml html css scss sql",
		Program:  "exe dll so dylib msi apk aab jar sys bin deb rpm appimage lib a o obj pdb class",
	} {
		for _, e := range strings.Fields(list) {
			m[e] = c
		}
	}
	return m
}()

// extension is the lower case text after the last dot, or "" without one.
func extension(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return ""
	}
	return strings.ToLower(name[i+1:])
}

// CategoryOf names the kind of a file.
func CategoryOf(name string) Category { return extensions[extension(name)] }

// Breakdown adds up the size of the files under n by category.
func Breakdown(n *Node) (out [Categories]int64) {
	var walk func(*Node)
	walk = func(n *Node) {
		if !n.IsDir() {
			out[CategoryOf(n.Name)] += n.Size
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(n)
	return out
}
