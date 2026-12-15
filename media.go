package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Assets are the pictures and volume levels of a source, read in the
// background and shared by every clip that uses it.
type Assets struct {
	mu     sync.Mutex
	thumbs [][]byte // thumbW*thumbH*3 bytes each
	every  float64  // seconds between thumbs
	peaks  []uint8  // loudest level per 1/50 s, 0..48 (dB above -48)
	cancel context.CancelFunc
}

const (
	thumbW, thumbH = 160, 90
	peakRate       = 50
)

// version changes while the source is still being read.
func (a *Assets) version() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.thumbs)<<24 + len(a.peaks)
}

func (a *Assets) thumb(t float64) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.thumbs) == 0 || a.every <= 0 {
		return nil
	}
	return a.thumbs[clamp(int(t/a.every), 0, len(a.thumbs)-1)]
}

// peak is the loudest level between two moments in the source.
func (a *Assets) peak(from, to float64) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	i, j := int(from*peakRate), int(math.Ceil(to*peakRate))
	p := 0
	for i = max(i, 0); i < max(j, i+1) && i < len(a.peaks); i++ {
		p = max(p, int(a.peaks[i]))
	}
	return p
}

// file is what ffmpeg reads for this source. Phone photos (HEIC) are stored in
// tiles that filters cannot use, so macOS turns them into a JPEG first.
func (m *Media) file() string {
	ext := strings.ToLower(filepath.Ext(m.Path))
	if ext != ".heic" && ext != ".heif" && ext != ".avif" {
		return m.Path
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return m.Path
	}
	sum := fnv.New64a()
	sum.Write([]byte(m.Path))
	if st, err := os.Stat(m.Path); err == nil {
		fmt.Fprint(sum, st.Size(), st.ModTime())
	}
	jpg := filepath.Join(dir, "klip", fmt.Sprintf("%x.jpg", sum.Sum64()))
	converting.Lock()
	defer converting.Unlock()
	if _, err := os.Stat(jpg); err == nil {
		return jpg
	}
	os.MkdirAll(filepath.Dir(jpg), 0o755)
	tmp := jpg + ".tmp.jpg"
	if exec.Command("sips", "-s", "format", "jpeg", "-s", "formatOptions", "95", m.Path, "--out", tmp).Run() != nil ||
		os.Rename(tmp, jpg) != nil {
		return m.Path
	}
	return jpg
}

var converting sync.Mutex

func probe(path string) (Media, error) {
	m := Media{Path: path, Name: filepath.Base(path)}
	file := m.file()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", file).Output()
	if err != nil {
		return m, fmt.Errorf("%s is not a video, picture or sound ffmpeg can read", m.Name)
	}
	var info struct {
		Format struct {
			Duration string `json:"duration"`
			Name     string `json:"format_name"`
		} `json:"format"`
		Streams []struct {
			Type     string `json:"codec_type"`
			Codec    string `json:"codec_name"`
			W        int    `json:"width"`
			H        int    `json:"height"`
			Rate     string `json:"avg_frame_rate"`
			Duration string `json:"duration"`
			Transfer string `json:"color_transfer"`
			Disp     struct {
				Cover int `json:"attached_pic"`
			} `json:"disposition"`
			Side []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return m, err
	}
	m.Dur, _ = strconv.ParseFloat(info.Format.Duration, 64)
	video := false
	for _, s := range info.Streams {
		switch {
		case s.Type == "audio":
			m.HasAudio = true
		case s.Type == "video" && s.Disp.Cover == 0 && !video:
			video = true
			m.W, m.H = s.W, s.H
			for _, d := range s.Side {
				if int(math.Abs(d.Rotation))%180 == 90 {
					m.W, m.H = m.H, m.W
				}
			}
			m.HDR = s.Transfer == "arib-std-b67" || s.Transfer == "smpte2084"
			fmt.Sscanf(s.Rate, "%d/%d", &m.FPSNum, &m.FPSDen)
			if d, err := strconv.ParseFloat(s.Duration, 64); err == nil && d > 0 {
				m.Dur = d
			}
		}
	}
	still := strings.Contains(info.Format.Name, "image2") || strings.HasSuffix(info.Format.Name, "_pipe")
	switch {
	case video && (still || m.Dur == 0):
		m.Kind, m.Dur, m.HasAudio = "image", 0, false
		// The size after the camera's rotation has been applied.
		info, _ := exec.Command("ffmpeg", "-nostdin", "-hide_banner", "-i", file, "-frames:v", "1", "-vf", "showinfo", "-f", "null", "-").CombinedOutput()
		if f := frameSize.FindSubmatch(info); f != nil {
			m.W, _ = strconv.Atoi(string(f[1]))
			m.H, _ = strconv.Atoi(string(f[2]))
		}
	case video:
		m.Kind = "video"
	case m.HasAudio:
		m.Kind = "audio"
	}
	if m.Kind == "" || m.Kind != "image" && m.Dur <= 0 {
		return m, fmt.Errorf("%s has nothing to play", m.Name)
	}
	return m, nil
}

var frameSize = regexp.MustCompile(`showinfo.* s:(\d+)x(\d+)`)

// loadAssets reads thumbs and levels, calling changed as they arrive.
func loadAssets(m Media, changed func()) *Assets {
	ctx, cancel := context.WithCancel(context.Background())
	a := &Assets{cancel: cancel}
	if m.Kind != "audio" {
		go a.loadThumbs(ctx, m, changed)
	}
	if m.HasAudio {
		go a.loadPeaks(ctx, m, changed)
	}
	return a
}

func (a *Assets) loadThumbs(ctx context.Context, m Media, changed func()) {
	args := []string{"-v", "error", "-nostdin"}
	every := math.Max(0.25, m.Dur/500)
	if m.Dur > 180 { // long films: keyframes only, so this stays quick
		args = append(args, "-skip_frame", "nokey")
	}
	args = append(args, "-i", m.file(), "-an", "-sn")
	vf := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", thumbW, thumbH, thumbW, thumbH)
	if m.Kind == "image" {
		every = 1
		args = append(args, "-frames:v", "1")
	} else {
		vf = fmt.Sprintf("setpts=PTS-STARTPTS,fps=%f:round=up,", 1/every) + vf
	}
	if m.HDR {
		vf += "," + sdr
	}
	args = append(args, "-vf", vf, "-pix_fmt", "rgb24", "-f", "rawvideo", "-")
	a.mu.Lock()
	a.every = every
	a.mu.Unlock()
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	defer cmd.Wait()
	for {
		b := make([]byte, thumbW*thumbH*3)
		if _, err := io.ReadFull(out, b); err != nil {
			return
		}
		a.mu.Lock()
		a.thumbs = append(a.thumbs, b)
		a.mu.Unlock()
		changed()
	}
}

func (a *Assets) loadPeaks(ctx context.Context, m Media, changed func()) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-i", m.Path, "-vn", "-sn",
		"-ac", "1", "-ar", "8000", "-f", "s16le", "-")
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	defer cmd.Wait()
	r := bufio.NewReaderSize(out, 64<<10)
	b := make([]byte, 8000/peakRate*2)
	for n := 1; ; n++ {
		if _, err := io.ReadFull(r, b); err != nil {
			changed()
			return
		}
		top := 0
		for i := 0; i < len(b); i += 2 {
			top = max(top, abs(int(int16(uint16(b[i])|uint16(b[i+1])<<8))))
		}
		a.mu.Lock()
		a.peaks = append(a.peaks, level(float64(top)/32768))
		a.mu.Unlock()
		if n%500 == 0 {
			changed()
		}
	}
}

// level turns an amplitude into dB above -48.
func level(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	return uint8(clamp(int(math.Round(20*math.Log10(v)+48)), 0, 48))
}

var mediaExt = map[string]bool{}

func init() {
	for _, e := range strings.Fields("mp4 mov m4v mkv webm avi mts m2ts mpg mpeg wmv flv 3gp ogv gif " +
		"png jpg jpeg webp heic heif avif bmp tif tiff " +
		"mp3 wav m4a aac flac ogg opus aiff aif caf wma klip") {
		mediaExt["."+e] = true
	}
}

// droppedPaths reads what a terminal pastes when files are dropped on it:
// paths that may be escaped, quoted, on separate lines, or file:// addresses.
func droppedPaths(text string) []string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r", "\n"))
	exists := func(p string) bool { _, err := os.Stat(p); return p != "" && err == nil }
	full := func(p string) string {
		p = strings.TrimSpace(p)
		if rest, ok := strings.CutPrefix(p, "file://"); ok {
			if u, err := url.PathUnescape(rest); err == nil {
				p = u
			}
		}
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			home, _ := os.UserHomeDir()
			p = filepath.Join(home, rest)
		}
		return p
	}
	if p := full(text); exists(p) {
		return expand(p)
	}
	var found []string
	for _, line := range strings.Split(text, "\n") {
		if p := full(line); exists(p) {
			found = append(found, expand(p)...)
			continue
		}
		for _, w := range shellWords(line) {
			if p := full(w); exists(p) {
				found = append(found, expand(p)...)
			}
		}
	}
	return found
}

// expand turns a folder into the media files in it.
func expand(p string) []string {
	p, _ = filepath.Abs(p)
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return []string{p}
	}
	list, _ := os.ReadDir(p)
	var out []string
	for _, e := range list {
		if ext := strings.ToLower(filepath.Ext(e.Name())); !e.IsDir() && mediaExt[ext] && ext != ".klip" && e.Name()[0] != '.' {
			out = append(out, filepath.Join(p, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func shellWords(s string) []string {
	var out []string
	var w strings.Builder
	var quote rune
	esc, open := false, false
	for _, r := range s {
		switch {
		case esc:
			w.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc, open = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				w.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, open = r, true
		case r == ' ' || r == '\t':
			if open {
				out = append(out, w.String())
				w.Reset()
				open = false
			}
		default:
			w.WriteRune(r)
			open = true
		}
	}
	if open {
		out = append(out, w.String())
	}
	return out
}
