// Package media reads source files and prepares what the editor needs to feel
// quick: small preview copies, filmstrips and waveforms.
package media

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"

	"offcut/internal/fonts"
	"offcut/internal/project"
	"offcut/internal/tools"
)

func Tool(name string) string {
	if v := os.Getenv("OFFCUT_" + strings.ToUpper(name)); v != "" {
		return v
	}
	if _, err := exec.LookPath(name); err != nil {
		if p := tools.Find("ffmpeg", name); p != "" {
			return p
		}
	}
	return name
}

// env lets ffmpeg's SVG renderer find the bundled fonts by name.
func env() []string {
	if c := fonts.Config(); c != "" {
		return append(os.Environ(), "FONTCONFIG_FILE="+c)
	}
	return nil
}

// Run executes ffmpeg/ffprobe and turns failures into the last useful line.
func Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, Tool(name), args...)
	cmd.Env = env()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Start()
	if err == nil {
		yield(ctx, cmd)
		err = cmd.Wait()
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%s is not installed. Install ffmpeg and try again", name)
		}
		return nil, fmt.Errorf("%s: %s", name, LastLines(errb.String(), 3))
	}
	return out.Bytes(), nil
}

// behind marks work nobody is waiting for. It gives way to playback and everything else.
type behind struct{}

func yield(ctx context.Context, cmd *exec.Cmd) {
	if ctx.Value(behind{}) != nil {
		lowPriority(cmd.Process.Pid)
	}
}

func LastLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "; ")
}

func num(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
func ratio(s string) float64 {
	a, b, ok := strings.Cut(s, "/")
	if !ok || num(b) == 0 {
		return num(a)
	}
	return num(a) / num(b)
}

// missing tells how much of an mp4 or mov is not there, 0 to 1. A download that
// stopped early still opens and claims its full length, then fails part way.
func missing(path string, size int64) float64 {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mov", ".m4v", ".m4a", ".3gp":
	default:
		return 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	at := int64(0)
	for range 10000 {
		var h [16]byte
		if n, _ := f.ReadAt(h[:], at); n < 8 {
			return 0
		}
		n := int64(binary.BigEndian.Uint32(h[:4]))
		if n == 1 {
			n = int64(binary.BigEndian.Uint64(h[8:]))
		}
		if n < 8 { // 0 runs to the end of the file, and anything else is not a box
			return 0
		}
		if at+n > size || at+n < at {
			if string(h[4:8]) != "mdat" { // leftovers after the last box do no harm
				return 0
			}
			return float64(at+n-size) / float64(at+n)
		}
		at += n
	}
	return 0
}

func Probe(ctx context.Context, path string) (*project.Media, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s", path)
	}
	if st.IsDir() {
		return nil, fmt.Errorf("%s is a folder", path)
	}
	if part := missing(path, st.Size()); part > 0 {
		return nil, fmt.Errorf("%s is incomplete: %.0f%% of it is missing. Copy or download it again, then import it", filepath.Base(path), math.Ceil(part*100))
	}
	b, err := Run(ctx, "ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", "file:"+path)
	if err != nil {
		return nil, fmt.Errorf("%s is not a video, audio or image file Offcut can read", filepath.Base(path))
	}
	var r struct {
		Format  struct{ Duration, Format_name string }
		Streams []struct {
			Codec_type, Codec_name, Duration, Avg_frame_rate, R_frame_rate, Color_space, Sample_aspect_ratio, Nb_frames string
			Width, Height                                                                                               int
			Disposition                                                                                                 struct{ Attached_pic int }
			Side_data_list                                                                                              []struct{ Rotation float64 }
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	m := &project.Media{Name: filepath.Base(path), Path: path, Duration: num(r.Format.Duration)}
	img := strings.Contains(r.Format.Format_name, "image2") || strings.HasSuffix(r.Format.Format_name, "_pipe")
	for _, s := range r.Streams {
		switch {
		case s.Codec_type == "video" && s.Disposition.Attached_pic == 0 && m.Width == 0:
			m.Width, m.Height, m.Codec, m.ColorSpace = s.Width, s.Height, s.Codec_name, s.Color_space
			if a, b, ok := strings.Cut(s.Sample_aspect_ratio, ":"); ok && num(a) > 0 && num(b) > 0 {
				m.Width = int(math.Round(float64(m.Width) * num(a) / num(b)))
			}
			for _, d := range s.Side_data_list {
				if int(math.Abs(d.Rotation))%180 == 90 {
					m.Width, m.Height = m.Height, m.Width
				}
			}
			if m.FPS = ratio(s.Avg_frame_rate); m.FPS == 0 {
				m.FPS = ratio(s.R_frame_rate)
			}
			if v := num(s.Duration); v > 0 {
				m.Duration = v
			}
			m.Kind = "video"
		case s.Codec_type == "audio":
			m.HasAudio = true
		}
	}
	if m.Kind == "video" && img {
		m.Kind, m.Duration, m.FPS = "image", 0, 0
	}
	if m.Kind == "" && m.HasAudio {
		m.Kind = "audio"
	}
	if m.Kind == "" || (m.Kind != "image" && m.Duration <= 0) {
		return nil, fmt.Errorf("%s has no picture or sound that can be used", m.Name)
	}
	return m, nil
}

// Key changes whenever the file does.
func Key(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	h := sha1.Sum([]byte(fmt.Sprintf("v2|%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())))
	return hex.EncodeToString(h[:10])
}

func CacheDir() string {
	c, err := os.UserCacheDir()
	if err != nil {
		c = os.TempDir()
	}
	return filepath.Join(c, "offcut")
}

// Assets is what the preview can use for one source file.
type Assets struct {
	Media    string  `json:"media"`
	Missing  bool    `json:"missing"`
	Proxy    bool    `json:"proxy"`
	Progress float64 `json:"progress"` // of the proxy
	Strip    *Strip  `json:"strip,omitempty"`
	Peaks    bool    `json:"peaks"`
	Error    string  `json:"error,omitempty"`
	Key      string  `json:"key"`
	// what is still being made, so the clips can say so
	Drawing   bool   `json:"drawing"`   // the filmstrip
	Listening bool   `json:"listening"` // the waveform
	Copying   string `json:"copying"`   // the proxy: "waiting" behind another file, "running", or "" when it is over
}

type Strip struct {
	Interval float64 `json:"interval"`
	Count    int     `json:"count"`
	Cols     int     `json:"cols"`
	W        int     `json:"w"`
	H        int     `json:"h"`
}

type Prep struct {
	mu    sync.Mutex
	state map[string]*Assets
	quick chan func()
	slow  chan func()
	ctx   context.Context
	stop  context.CancelFunc
	On    func(Assets)
}

const PeaksPerSecond = 50

func NewPrep(on func(Assets)) *Prep {
	ctx, stop := context.WithCancel(context.WithValue(context.Background(), behind{}, true))
	p := &Prep{state: map[string]*Assets{}, quick: make(chan func(), 4096), slow: make(chan func(), 4096), ctx: ctx, stop: stop, On: on}
	for _, q := range []chan func(){p.quick, p.quick, p.slow} {
		go func() {
			for {
				select {
				case f := <-q:
					safely(f)
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	return p
}

// safely keeps a fault in one background job from closing the whole app.
func safely(f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "offcut: a background job failed: %v\n%s", r, debug.Stack())
		}
	}()
	f()
}

func (p *Prep) Close() { p.stop() }

func (p *Prep) All() []Assets {
	p.mu.Lock()
	defer p.mu.Unlock()
	o := []Assets{}
	for _, a := range p.state {
		o = append(o, *a)
	}
	return o
}

func (p *Prep) set(id string, f func(*Assets)) {
	p.mu.Lock()
	a := p.state[id]
	f(a)
	c := *a
	p.mu.Unlock()
	if p.On != nil && p.ctx.Err() == nil {
		p.On(c)
	}
}

// Path of a prepared file for a media item, such as "proxy.mp4".
func File(m *project.Media, name string) string {
	return filepath.Join(CacheDir(), "media", Key(m.Path), name)
}

func exists(p string) bool { st, err := os.Stat(p); return err == nil && st.Size() > 0 }

func (p *Prep) Add(m *project.Media) {
	p.mu.Lock()
	if a, ok := p.state[m.ID]; ok && !a.Missing && a.Key == Key(m.Path) {
		p.mu.Unlock()
		return
	}
	key := Key(m.Path)
	a := &Assets{Media: m.ID, Missing: key == "", Key: key}
	if key != "" {
		a.Drawing, a.Listening, a.Copying = m.Kind != "audio", m.HasAudio, "waiting"
	}
	p.state[m.ID] = a
	p.mu.Unlock()
	p.set(m.ID, func(*Assets) {})
	if key == "" {
		return
	}
	m2 := *m
	dir := filepath.Dir(File(m, "x"))
	_ = os.MkdirAll(dir, 0o755)
	// what was made on an earlier day is ready now, not after the files in the queue
	do := func(q chan func(), file string, f func()) {
		if exists(filepath.Join(dir, file)) {
			safely(f)
		} else {
			q <- f
		}
	}
	if m.Kind != "audio" {
		do(p.quick, "strip.jpg", func() {
			s, err := strip(p.ctx, &m2, dir)
			p.set(m2.ID, func(a *Assets) {
				a.Drawing = false
				if a.Strip = s; err != nil {
					a.Error = err.Error()
				}
			})
		})
	}
	if m.HasAudio {
		do(p.quick, "peaks.bin", func() {
			err := peaks(p.ctx, &m2, filepath.Join(dir, "peaks.bin"))
			p.set(m2.ID, func(a *Assets) { a.Peaks, a.Listening = err == nil, false })
		})
	}
	do(p.slow, proxyName(m.Kind), func() {
		if !exists(filepath.Join(dir, proxyName(m2.Kind))) {
			p.set(m2.ID, func(a *Assets) { a.Copying = "running" })
		}
		err := proxy(p.ctx, &m2, dir, func(f float64) { p.set(m2.ID, func(a *Assets) { a.Progress = f }) })
		p.set(m2.ID, func(a *Assets) {
			a.Copying = ""
			if a.Proxy = err == nil; err != nil {
				a.Error = err.Error()
			}
		})
	})
}

func proxyName(kind string) string {
	return map[string]string{"video": "proxy.mp4", "audio": "proxy.m4a", "image": "proxy.png"}[kind]
}

func even(v float64) int { return max(2, int(math.Round(v/2))*2) }

func strip(ctx context.Context, m *project.Media, dir string) (*Strip, error) {
	s := &Strip{H: 60, Cols: 20, Count: 1, Interval: 1}
	s.W = min(480, even(60*float64(m.Width)/float64(m.Height)))
	if m.Kind == "video" {
		s.Interval = math.Max(0.5, m.Duration/200)
		s.Count = max(1, int(math.Ceil(m.Duration/s.Interval)))
	}
	out := filepath.Join(dir, "strip.jpg")
	if exists(out) {
		return s, nil
	}
	rows := (s.Count + s.Cols - 1) / s.Cols
	vf := fmt.Sprintf("scale=%d:%d,setsar=1", s.W, s.H)
	if m.Kind == "video" {
		vf = fmt.Sprintf("fps=1/%g:start_time=0:round=near,%s,tile=%dx%d", s.Interval, vf, s.Cols, rows)
	}
	args := []string{"-v", "error", "-y"}
	if m.Kind == "video" && s.Interval > 2 {
		args = append(args, "-skip_frame", "nokey")
	}
	args = append(args, "-i", "file:"+m.Path, "-an", "-vf", vf, "-frames:v", "1", "-q:v", "5", "-f", "mjpeg", out+".tmp")
	if _, err := Run(ctx, "ffmpeg", args...); err != nil {
		return nil, err
	}
	return s, os.Rename(out+".tmp", out)
}

func peaks(ctx context.Context, m *project.Media, out string) error {
	if exists(out) {
		return nil
	}
	const rate = 8000
	cmd := exec.CommandContext(ctx, Tool("ffmpeg"), "-v", "error", "-i", "file:"+m.Path, "-vn", "-ac", "1", "-ar", strconv.Itoa(rate), "-f", "s16le", "-")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	yield(ctx, cmd)
	r := bufio.NewReaderSize(pipe, 1<<16)
	buf := make([]byte, rate/PeaksPerSecond*2)
	var res []byte
	for {
		n, err := io.ReadFull(r, buf)
		pk := 0
		for i := 0; i+1 < n; i += 2 {
			pk = max(pk, absInt(int(int16(binary.LittleEndian.Uint16(buf[i:])))))
		}
		if n > 0 {
			res = append(res, byte(min(255, pk/128)))
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		return err
	}
	if len(res) == 0 {
		res = []byte{0}
	}
	if err := os.WriteFile(out+".tmp", res, 0o644); err != nil {
		return err
	}
	return os.Rename(out+".tmp", out)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// proxy makes a small, seek-friendly copy: a keyframe every few frames means
// scrubbing never has to decode far.
func proxy(ctx context.Context, m *project.Media, dir string, on func(float64)) error {
	name := proxyName(m.Kind)
	out := filepath.Join(dir, name)
	if exists(out) {
		return nil
	}
	tmp := filepath.Join(dir, "tmp-"+name)
	in := []string{"-v", "error", "-y", "-progress", "pipe:1", "-i", "file:" + m.Path}
	var args []string
	switch m.Kind {
	case "image":
		args = append(in, "-frames:v", "1", "-vf", "scale='min(1920,iw)':-2", "-f", "image2", "-c:v", "png", tmp)
	case "audio":
		args = append(in, "-vn", "-c:a", "aac", "-b:a", "128k", "-ac", "2", tmp)
	default:
		w, h := 960.0, 540.0
		if m.Height > m.Width {
			w, h = 540, 960
		}
		k := math.Min(1, math.Min(w/float64(m.Width), h/float64(m.Height)))
		vf := fmt.Sprintf("scale=%d:%d:%s:out_color_matrix=bt709:out_range=tv,setsar=1,format=yuv420p", even(float64(m.Width)*k), even(float64(m.Height)*k), InMatrix(m))
		fps := math.Min(60, m.FPS)
		args = append(in, "-map", "0:v:0", "-map", "0:a:0?", "-vf", vf, "-r", fmt.Sprintf("%.5f", fps), "-c:v", "libx264", "-preset", "ultrafast", "-tune", "fastdecode", "-crf", "24", "-g", "8", "-bf", "0",
			"-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-c:a", "aac", "-b:a", "128k", "-ac", "2", "-movflags", "+faststart", tmp)
	}
	if err := Progress(ctx, args, m.Duration, on); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, out)
}

// Still returns the frame that is on screen at t seconds into a video, as a
// JPEG the size of the preview copy. It is quick enough to follow a drag.
func Still(ctx context.Context, m *project.Media, t float64) ([]byte, error) {
	in, from := File(m, "proxy.mp4"), "in_color_matrix=bt709:in_range=tv"
	if !exists(in) {
		in, from = m.Path, InMatrix(m)
	}
	size := "scale=w='min(960,iw)':h='min(960,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2:" + from + ":out_color_matrix=bt601:out_range=pc,format=yuvj420p"
	grab := func(vf string, seek ...string) ([]byte, error) {
		a := append([]string{"-v", "error", "-threads", "1"}, seek...)
		return Run(ctx, "ffmpeg", append(a, "-i", "file:"+in, "-an", "-sn", "-frames:v", "1", "-vf", vf, "-q:v", "2", "-c:v", "mjpeg", "-f", "image2pipe", "-")...)
	}
	fps := 30.0
	if m.FPS > 0 {
		fps = math.Min(60, m.FPS)
	}
	// ffmpeg gives the first frame that starts at or after the time asked for
	at := (math.Floor(t*fps+0.01) - 0.5) / fps
	b, err := grab(size, "-ss", fmt.Sprintf("%.5f", math.Max(0, at)))
	for _, back := range []float64{1, 5, 30} { // past the last picture: sound can go on for longer
		if err != nil || len(b) > 0 {
			break
		}
		b, err = grab(size+",reverse", "-ss", fmt.Sprintf("%.5f", math.Max(0, at-back)))
	}
	if err == nil && len(b) == 0 {
		err = errors.New("there is no picture at that time")
	}
	return b, err
}

// InMatrix tells swscale how to read the source when the file does not say.
func InMatrix(m *project.Media) string {
	switch {
	case m.ColorSpace == "bt709":
		return "in_color_matrix=bt709"
	case strings.HasPrefix(m.ColorSpace, "bt2020"):
		return "in_color_matrix=bt2020"
	case m.ColorSpace == "smpte170m" || m.ColorSpace == "bt470bg":
		return "in_color_matrix=bt601"
	case m.Height >= 720 || m.Width >= 1280:
		return "in_color_matrix=bt709"
	}
	return "in_color_matrix=bt601"
}

// Progress runs ffmpeg with -progress pipe:1 and reports a 0..1 fraction.
func Progress(ctx context.Context, args []string, total float64, on func(float64)) error {
	cmd := exec.CommandContext(ctx, Tool("ffmpeg"), args...)
	cmd.Env = env()
	var errb bytes.Buffer
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("ffmpeg is not installed. Install ffmpeg and try again")
		}
		return err
	}
	yield(ctx, cmd)
	sc := bufio.NewScanner(pipe)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok && total > 0 && on != nil {
			on(math.Max(0, math.Min(1, num(v)/1e6/total)))
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %s", LastLines(errb.String(), 3))
	}
	return nil
}

type Range struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

var silRe = regexp.MustCompile(`silence_(start|end): (-?[\d.]+)`)

// Silences finds quiet stretches, in source seconds.
func Silences(ctx context.Context, m *project.Media, db, minLen float64) ([]Range, error) {
	if !m.HasAudio {
		return nil, fmt.Errorf("%s has no sound", m.Name)
	}
	cmd := exec.CommandContext(ctx, Tool("ffmpeg"), "-hide_banner", "-nostats", "-i", "file:"+m.Path, "-vn", "-af", fmt.Sprintf("silencedetect=noise=%gdB:d=%g", db, minLen), "-f", "null", "-")
	b, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg: %s", LastLines(string(b), 2))
	}
	rs := []Range{}
	open := -1.0
	for _, x := range silRe.FindAllStringSubmatch(string(b), -1) {
		if v := math.Max(0, num(x[2])); x[1] == "start" {
			open = v
		} else if open >= 0 {
			rs = append(rs, Range{open, v})
			open = -1
		}
	}
	if open >= 0 {
		rs = append(rs, Range{open, m.Duration})
	}
	return rs, nil
}

var ptsRe = regexp.MustCompile(`pts_time:([\d.]+)`)

// Scenes finds hard cuts inside a source, in source seconds.
func Scenes(ctx context.Context, m *project.Media, threshold float64) ([]float64, error) {
	if m.Kind != "video" {
		return nil, fmt.Errorf("%s is not a video", m.Name)
	}
	cmd := exec.CommandContext(ctx, Tool("ffmpeg"), "-hide_banner", "-nostats", "-i", "file:"+m.Path, "-an", "-vf", fmt.Sprintf("scale=320:-2,select='gt(scene,%g)',showinfo", threshold), "-f", "null", "-")
	b, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg: %s", LastLines(string(b), 2))
	}
	out := []float64{}
	for _, x := range ptsRe.FindAllStringSubmatch(string(b), -1) {
		out = append(out, num(x[1]))
	}
	return out, nil
}

type Word struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Text string  `json:"text"`
}

// ErrNoWhisper means captions have not been set up on this computer.
var ErrNoWhisper = errors.New("captions need a one-time download. Choose Set up captions in the app, or run `offcut setup captions`")

// Transcribe turns speech into timed lines, on this computer, and caches the
// result. It uses the Whisper that Offcut downloads, or one already installed:
// both the openai-whisper and whisper.cpp command lines are understood.
func Transcribe(ctx context.Context, m *project.Media, model, lang string) ([]Word, error) {
	if !m.HasAudio {
		return nil, fmt.Errorf("%s has no sound", m.Name)
	}
	cpp, weights := tools.Find("captions", "whisper-cli"), tools.Find("captions", "model.bin")
	if cpp == "" || weights == "" || model != "" { // a model was asked for by name: use the person's own Whisper
		cpp, weights = "", os.Getenv("OFFCUT_WHISPER_MODEL")
		if exists(model) {
			weights = model
		}
		if p, err := exec.LookPath("whisper-cli"); err == nil {
			cpp = p
		}
	}
	py, _ := exec.LookPath("whisper")
	if exists(weights) && cpp != "" {
		py = ""
	} else if py == "" {
		if cpp != "" {
			return nil, errors.New("whisper-cli needs a model file: set OFFCUT_WHISPER_MODEL to a ggml .bin file")
		}
		return nil, ErrNoWhisper
	}
	if model == "" {
		model = "base"
	}
	cache := File(m, "transcript2-"+regexp.MustCompile(`[^\w.-]`).ReplaceAllString(filepath.Base(model)+lang, "_")+".json")
	if b, err := os.ReadFile(cache); err == nil {
		var w []Word
		if json.Unmarshal(b, &w) == nil {
			return w, nil
		}
	}
	tmp, err := os.MkdirTemp("", "offcut-whisper")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	wav := filepath.Join(tmp, "audio.wav")
	if _, err := Run(ctx, "ffmpeg", "-v", "error", "-y", "-i", "file:"+m.Path, "-vn", "-ac", "1", "-ar", "16000", wav); err != nil {
		return nil, err
	}
	var words []Word
	if py != "" {
		a := []string{wav, "--model", model, "--output_format", "json", "--output_dir", tmp, "--verbose", "False"}
		if lang != "" {
			a = append(a, "--language", lang)
		}
		if _, err := Run(ctx, py, a...); err != nil {
			return nil, err
		}
		var r struct {
			Segments []struct {
				Start, End float64
				Text       string
			}
		}
		b, err := os.ReadFile(filepath.Join(tmp, "audio.json"))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		for _, s := range r.Segments {
			words = append(words, Word{s.Start, s.End, strings.TrimSpace(s.Text)})
		}
	} else {
		if lang == "" {
			lang = "auto"
		}
		if _, err := Run(ctx, cpp, "-m", weights, "-f", wav, "-l", lang, "-t", strconv.Itoa(max(1, min(8, runtime.NumCPU()-1))), "-ml", "42", "-sow", "-oj", "-of", filepath.Join(tmp, "audio")); err != nil {
			return nil, err
		}
		var r struct {
			Transcription []struct {
				Offsets struct{ From, To float64 }
				Text    string
			}
		}
		b, err := os.ReadFile(filepath.Join(tmp, "audio.json"))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		for _, s := range r.Transcription {
			words = append(words, Word{s.Offsets.From / 1000, s.Offsets.To / 1000, strings.TrimSpace(s.Text)})
		}
	}
	_ = os.MkdirAll(filepath.Dir(cache), 0o755)
	b, _ := json.Marshal(words)
	_ = os.WriteFile(cache, b, 0o644)
	return words, nil
}
