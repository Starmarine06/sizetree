# sizetree

See what is filling your drives, and delete it. A window and a terminal
interface in one program, for Windows, macOS and Linux. No webview.

![The map view](docs/map.png)

## What it does

- Scans every local drive, or the folders you name
- **Tree**: folders by size, with colored share bars
- **Map**: every folder and file as a block, sized by the space it takes and
  colored by type. Click to select, double click to open, Backspace to go up
- **Search as you type** across millions of files
- Moves things to the Recycle Bin or Trash, or deletes them for good
- Opens the last scan at once and refreshes it in the background

## Search

| Type this        | To find                                        |
|------------------|------------------------------------------------|
| `holiday beach`  | both words in the name or the folders above it |
| `"new folder"`   | an exact phrase                                |
| `cache -chrome`  | leave out matching names and all inside them   |
| `.mp4`, `ext:iso`| an extension                                   |
| `type:video`     | video, image, audio, archive, game, document, code, program, folder, file |
| `>1gb`, `<10mb`  | by size                                        |
| `older:1y`       | not changed for a year (`d`, `w`, `m`, `y`)    |
| `newer:7d`       | changed in the last week                       |

If nothing matches exactly, words of four letters or more are tried again with
one typo allowed, so `skyrmi` still finds `Skyrim`.

![Searching](docs/search.png)

## Install

You need [Go](https://go.dev/dl/) and, for the window, a C compiler.

| System  | C compiler and libraries |
|---------|--------------------------|
| Windows | `winget install BrechtSanders.WinLibs.POSIX.UCRT` |
| macOS   | `xcode-select --install` |
| Debian, Ubuntu | `sudo apt install gcc libgl1-mesa-dev xorg-dev libxkbcommon-dev libwayland-dev` |

```sh
git clone https://github.com/Starmarine06/sizetree
cd sizetree
go build -trimpath -ldflags="-s -w" .
```

The first build compiles the window toolkit and can take ten minutes or more.
With `CGO_ENABLED=0` you get the terminal interface only.

## Use

```sh
sizetree            # open the window and scan all local drives
sizetree X:\Games   # scan one folder (several can be given)
```

On Windows, double clicking `sizetree.exe` does the same as the first line. If
the program is not on your PATH, run it as `.\sizetree` (Windows) or
`./sizetree` from its folder.

### First run

1. The scan starts by itself and the bottom line shows its progress.
2. Folders appear biggest first. Open one to see what is inside.
3. Press **Map** to see the same thing as colored blocks.
4. Select something and press **Move to Recycle Bin** (or Trash).
5. Empty the bin to get the space back.

The next start shows the last scan straight away and refreshes it behind your
back. Until the fresh scan is in, permanent delete is switched off.

### The window

| Button or control | What it does |
|-------------------|--------------|
| Tree              | folders and files with their size, share and item count |
| Map               | blocks sized by space; the legend totals each file type and clicking a type lists it |
| Largest files     | the 500 biggest files anywhere |
| Rescan            | read the drives again |
| Type and size     | narrow a search without typing filters |
| Tree order        | sort by size, name, items or newest |
| ?                 | the search syntax |

To delete several things at once, tick their boxes and press a delete button.
Ticked items win over the highlighted row, and the confirmation lists what will
go. Right click any item for **Show in file manager**, **Copy path**, **Show in
tree** (from the map or a search) and delete.

| Key | Action |
|-----|--------|
| `Ctrl+F` (`Cmd+F`) | go to the search box |
| `Down`             | from the search box to the results |
| `Esc`              | leave the search results |
| `Delete`           | move to the Recycle Bin or Trash |
| `Shift+Delete`     | delete for good |
| `F5`               | rescan |
| `Backspace`        | up one folder on the map |

### The terminal interface

```sh
sizetree -tui
```

| Key | Action |
|-----|--------|
| arrows or `h j k l`     | move, open and close folders |
| `PgUp` `PgDn` `g` `G`   | page up, page down, top, bottom |
| `s`                     | change the sort order |
| `f`                     | largest files |
| `/`                     | search (type, then `Enter`) |
| `Space`                 | mark several |
| `d`                     | move to the Recycle Bin or Trash |
| `D`                     | delete for good |
| `o`                     | show in the file manager |
| `r`                     | rescan the selected folder |
| `e`                     | folders that could not be read |
| `?`                     | help |
| `q`                     | quit |

### Reports

`-print` and `-json` write to standard output and delete nothing.

```sh
sizetree -print -depth 2 -top 10 X:\Games
sizetree -json -depth 3 -top 0 X:\Games > games.json
```

| Flag       | Meaning |
|------------|---------|
| `-tui`     | terminal interface instead of the window |
| `-print`   | print a tree and exit |
| `-json`    | print the tree as JSON and exit |
| `-depth N` | levels shown by `-print` and `-json` (default 2) |
| `-top N`   | items per folder for `-print` and `-json` (default 10, 0 = all) |
| `-network` | include network drives |
| `-fresh`   | do not show the saved scan while scanning |

Flags go before folder names.

### Saved scans

They live in `sizetree` inside your cache folder (`%LOCALAPPDATA%` on Windows,
`~/Library/Caches` on macOS, `~/.cache` on Linux). Delete that folder to start
clean.

## Safety

- System and profile folders cannot be deleted
- Links are never followed, and other mounted drives are left alone
- Permanent delete asks you to type `delete`, and waits for a fresh scan
- On macOS, Trash has no "Put Back" for items moved here

## Limits

- The first scan of a large system drive is slow: about 10 minutes for 2.3
  million files on the Windows PC it was measured on. Data drives are far
  quicker, and later starts show the saved scan straight away
- macOS and Linux are built and tested by CI but have had little use by hand

## Code

| Folder             | Holds                                     |
|--------------------|-------------------------------------------|
| `internal/scan`    | parallel walker, size tree, search, drives |
| `internal/treemap` | block layout of the map                   |
| `internal/remove`  | protected paths, Trash, permanent delete  |
| `internal/gui`     | the window (Fyne)                         |
| `internal/ui`      | the terminal interface                    |
| `internal/cache`   | the saved scan                            |
| `internal/shell`   | show in file manager                      |

## License

[MIT](LICENSE)
