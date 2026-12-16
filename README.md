# Klip

A video editor in the terminal. Go for the interface and the sound mix, ffmpeg for reading and writing video.

## Install

You need Go 1.27 or newer and both `ffmpeg` and `ffprobe` on your `PATH` (`brew install ffmpeg` on macOS).

```sh
go install github.com/lassejlv/klip@latest
```

If your shell can't find `klip`, add Go's bin directory (usually `$(go env GOPATH)/bin`) to your `PATH`.

## Usage

```sh
klip                  # continue where you left off
klip beach.mov song.mp3
klip export holiday.klip holiday.mp4
```

Drop files on the window to add them. Press `?` for all keys. In a terminal with the Kitty graphics protocol (Termy, Ghostty, Kitty) everything is drawn with real pixels. In other terminals, and inside tmux, it uses dithered characters instead. `KLIP_GRAPHICS=off` forces that.

## Cut a highlight

Save 12 seconds of video without opening the editor:

```sh
klip cut demo.mov --from 1:12 --to 1:24 -o highlight.mp4
```

Times can be seconds (`72.5`), `M:SS` or `H:MM:SS`, with optional fractional seconds. Klip rounds both times to the nearest project frame, includes the start and stops before the end. It leaves the source alone and won't overwrite an existing output.

Leave off `-o` to open the full recording with that range selected:

```sh
klip cut demo.mov --from 1:12 --to 1:24
```

| Key | Action |
|---|---|
| `Space` | Loop the selection or pause |
| `1` / `2` | Move the start one frame earlier / later |
| `3` / `4` | Move the end one frame earlier / later |
| `I` / `O` | Set the start / end at the playhead |
| `e` | Export just the selection |
| `Esc` | Clear the selection and return to the whole film |
| `b` | Save a named copy of the selected range |
| `B` | Browse highlights. Press `Enter` to select one or `x` to delete it |

Use `Ctrl+S` to save the project. Highlights mark times on the timeline, so changing the selection doesn't change a saved highlight. Export them all to separate MP4 files with:

```sh
klip export demo.klip --highlights clips/
```

Klip checks all names and ranges before exporting. If any output already exists, the batch stops before writing any clips. `klip export demo.klip film.mp4` still exports the whole film.

## Development

From the repository root, run `go build -o klip .` to build locally or `go install .` to install your checkout.

| File | What it does |
|---|---|
| `model.go` | the film: clips, trimming, splitting, undo-safe copies, project files |
| `timeline.go`, `draw.go`, `inspect.go`, `modals.go` | the interface |
| `term.go`, `screen.go`, `dither.go` | input, and drawing with characters |
| `kitty.go`, `shm_*.go`, `pixels.go` | the Kitty graphics protocol, and everything drawn with pixels |
| `player.go`, `mixer.go` | preview, and the sound mix the export also uses |
| `filters.go`, `export.go` | ffmpeg filters shared by preview and export |

`go test .` renders real films and checks that picture and sound stay together, and throws random input at the whole app.
