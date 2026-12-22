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
sizetree                 # window, all local drives
sizetree X:\Games        # one folder
sizetree -tui            # terminal interface, ? lists the keys
sizetree -print -depth 2 # print a tree
sizetree -json           # the same as JSON
sizetree -network        # include network drives
sizetree -fresh          # ignore the saved scan
```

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
