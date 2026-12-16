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
