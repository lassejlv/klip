# Klip

A video editor in the terminal. Go for the interface and the sound mix, ffmpeg for reading and writing video.

## Install

You need Go 1.27 or newer. The terminal editor and video exports also need `ffmpeg` and `ffprobe` on your `PATH` (`brew install ffmpeg` on macOS).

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

## Dither Studio

Select a video or image clip and press `D` (Shift+D), or click **Dither** in the timeline toolbar. You can also open the studio directly:

```sh
klip dither demo.mp4
klip dither photo.jpg
klip dither holiday.klip
```

The six previews show the clip in Riso duo, Classic, Blueprint, Game Boy, Vermilion and Amber. The terminal uses FFmpeg's palette filters with colors from [diths](https://diths.design). Use a current FFmpeg with `paletteuse` and Atkinson support.

| Key | Action |
|---|---|
| `1`–`6` | Pick a preset |
| `↑` / `↓` | Choose a setting |
| `←` / `→` | Change the algorithm, palette, pixel size, strength, brightness, contrast or inversion |
| `c` | Enter 2–8 hex colors, e.g. `#101010 #ff7040 #fff5dc` |
| `Tab` | Compare with the undithered clip |
| `Space` / `,` / `.` | Loop the clip / step back / step forward |
| `r` | Reset to the current preset |
| `Enter` / `Esc` | Apply as one undoable edit / discard changes |
| `x` | Remove the clip's dither effect |

Press `e` back in the editor to export. The effect is saved per clip in the project and renders on every frame, including selection and highlight exports. The source files stay unchanged. The `p` preview style is separate and doesn't affect exports.

### Optional browser studio

`klip dither --web [file]` opens a local browser workspace powered by the diths JavaScript engine. Pick a preset, try a different algorithm, or click an ink to change its color. Drag the divider in **Split** to compare against the original. The filename menu also has five generated patterns to try without a file.

Export the current image or video frame as PNG, WebP or SVG, or save the diths recipe as JSON. Images over 4096 pixels on the long side are scaled down before processing. The studio uses your browser's media decoders and doesn't render whole videos.

Everything runs locally. No separate `dith` install or network connection is needed. Press `Ctrl+C` in the terminal to stop the server. To choose the port and open the printed address yourself, run `klip dither --no-browser --port 8080`.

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
| `print.go`, `print_studio.go` | terminal Dither Studio and its shared preview/export filters |
| `studio.go`, `studio/` | optional browser studio, embedded into the Go binary |

Studio assets are checked in so `go install` needs no frontend build. The browser engine is `diths@1.0.0` (`bun build node_modules/diths/dist/index.js --target=browser --minify --outfile=studio/assets/diths.js`), the font is Inter Latin from `@fontsource-variable/inter@5.3.2`, and the two-tone icons are from [Lunicons](https://lunicons.app). Licenses for diths and Inter are in `studio/assets/`.

`go test .` renders real films and checks that picture and sound stay together, and throws random input at the whole app.
