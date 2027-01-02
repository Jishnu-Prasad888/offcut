package render

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/scene"
)

type Preset struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about"`
	Ext   string `json:"ext"`
	Short int    `json:"short"` // shorter side in px; 0 = same as project
	CRF   int    `json:"-"`
	Speed string `json:"-"`
}

var Presets = []Preset{
	{"standard", "Standard", "MP4 at your project size. Right for YouTube and most uploads.", "mp4", 0, 19, "veryfast"},
	{"best", "Best quality", "MP4 at your project size, slower and larger.", "mp4", 0, 16, "medium"},
	{"small", "Small file", "720p MP4 for messages and email.", "mp4", 720, 27, "veryfast"},
	{"draft", "Draft", "Quick 480p MP4 to check the edit.", "mp4", 480, 30, "ultrafast"},
	{"webm", "WebM", "VP9 for websites. Slow to make.", "webm", 0, 32, ""},
	{"gif", "GIF", "Silent, 480p, 15 frames a second. Best under 10 seconds.", "gif", 480, 24, "veryfast"},
	{"mp3", "MP3", "Sound only.", "mp3", 0, 0, ""},
	{"wav", "WAV", "Sound only, uncompressed.", "wav", 0, 0, ""},
}

func FindPreset(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

type Job struct {
	Preset  string
	Out     string
	From    float64
	To      float64
	Encoder string // "" = software
	CacheIn string // project folder
}

type Stats struct {
	Seconds float64 `json:"seconds"`
	Took    float64 `json:"took"`
	Pieces  int     `json:"pieces"`
	Reused  int     `json:"reused"`
	Bytes   int64   `json:"bytes"`
}

func outSize(p *project.Project, short int) size {
	w, h := float64(p.Width), float64(p.Height)
	if short > 0 && float64(short) < math.Min(w, h) {
		k := float64(short) / math.Min(w, h)
		w, h = w*k, h*k
	}
	return size{ev(w), ev(h)}
}

var (
	hwOnce sync.Once
	hwList []string
)

// Encoders reports hardware H.264 encoders that really work on this machine.
func Encoders() []string {
	hwOnce.Do(func() {
		hwList = []string{}
		for _, e := range []string{"h264_nvenc", "h264_videotoolbox", "h264_vaapi", "h264_qsv"} {
			ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			pre, vf, enc := encArgs(e, 19, "veryfast")
			a := append([]string{"-v", "error"}, pre...)
			f := "null"
			if vf != "" {
				f = vf
			}
			a = append(a, "-f", "lavfi", "-i", "color=black:s=640x360:r=30:d=0.2", "-vf", f)
			a = append(append(a, enc...), "-f", "null", "-")
			if _, err := media.Run(ctx, "ffmpeg", a...); err == nil {
				hwList = append(hwList, e)
			}
			stop()
		}
	})
	return hwList
}

func encArgs(enc string, crf int, speed string) (pre []string, filter string, args []string) {
	q := fmt.Sprint(crf)
	switch enc {
	case "h264_nvenc":
		return nil, "", []string{"-c:v", enc, "-preset", "p4", "-rc", "vbr", "-cq", q, "-b:v", "0"}
	case "h264_videotoolbox":
		return nil, "", []string{"-c:v", enc, "-q:v", fmt.Sprint(100 - crf*2)}
	case "h264_vaapi":
		return []string{"-vaapi_device", "/dev/dri/renderD128"}, "format=nv12,hwupload", []string{"-c:v", enc, "-qp", q}
	case "h264_qsv":
		return nil, "format=nv12", []string{"-c:v", enc, "-global_quality", q}
	}
	return nil, "", []string{"-c:v", "libx264", "-preset", speed, "-crf", q, "-pix_fmt", "yuv420p"}
}

func Export(ctx context.Context, p *project.Project, j Job, on func(frac float64, what string)) (Stats, error) {
	var st Stats
	pr, ok := FindPreset(j.Preset)
	if !ok {
		return st, fmt.Errorf("no export preset %q", j.Preset)
	}
	dur := p.Duration()
	a, b := p.Snap(math.Max(0, j.From)), dur
	if j.To > 0 {
		b = p.Snap(math.Min(j.To, dur))
	}
	if dur == 0 {
		return st, errors.New("the timeline is empty. Add a clip first")
	}
	if b <= a {
		return st, errors.New("there is nothing between those times")
	}
	for _, m := range p.Media {
		if m.Path == j.Out {
			return st, fmt.Errorf("%s is one of the project's source files. Choose another name", filepath.Base(j.Out))
		}
	}
	if on == nil {
		on = func(float64, string) {}
	}
	start := time.Now()
	st.Seconds = b - a
	if err := os.MkdirAll(filepath.Dir(j.Out), 0o755); err != nil {
		return st, err
	}
	tmp := filepath.Join(filepath.Dir(j.Out), "."+filepath.Base(j.Out)+".part")
	defer os.Remove(tmp)

	aArgs, err := audio(p, a, b)
	if err != nil {
		return st, err
	}
	finish := func() (Stats, error) {
		if err := os.Rename(tmp, j.Out); err != nil {
			return st, err
		}
		if s, err := os.Stat(j.Out); err == nil {
			st.Bytes = s.Size()
		}
		st.Took = time.Since(start).Seconds()
		on(1, "Done")
		return st, nil
	}
	if pr.Ext == "mp3" || pr.Ext == "wav" {
		if aArgs == nil {
			return st, errors.New("this part of the timeline has no sound")
		}
		enc := []string{"-c:a", "libmp3lame", "-b:a", "256k", "-f", "mp3"}
		if pr.Ext == "wav" {
			enc = []string{"-c:a", "pcm_s16le", "-f", "wav"}
		}
		args := append([]string{"-v", "error", "-y", "-progress", "pipe:1"}, aArgs...)
		args = append(append(args, "-map", "[aout]"), append(enc, tmp)...)
		if err := media.Progress(ctx, args, b-a, func(f float64) { on(f*0.98, "Mixing sound") }); err != nil {
			return st, err
		}
		return finish()
	}

	work := p
	if pr.Ext == "gif" && p.FPS > 15 { // keep every edit where it is, sample fewer frames
		q := p.Clone()
		q.FPS = 15
		work = q
	}
	out := outSize(p, pr.Short)
	cache := filepath.Join(j.CacheIn, ".offcut", "cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return st, err
	}

	segs := segments(work, a, b)
	st.Pieces = len(segs)
	files := make([]string, len(segs))
	prog := make([]float64, len(segs))
	var mu sync.Mutex
	report := func() {
		s := 0.0
		for i, f := range prog {
			s += f * (segs[i][1] - segs[i][0])
		}
		on(0.02+0.93*s/(b-a), "Rendering")
	}
	workers := max(1, min(4, runtime.NumCPU()/3))
	if j.Encoder != "" {
		workers = min(workers, 2)
	}
	ctx2, cancel := context.WithCancel(ctx)
	defer cancel()
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var first error
	for i, s := range segs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx2.Err() != nil {
				return
			}
			f, hit, err := segment(ctx2, work, out, s[0], s[1], pr, j.Encoder, cache, func(v float64) {
				mu.Lock()
				prog[i] = v
				report()
				mu.Unlock()
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if first == nil {
					first = err
					cancel()
				}
				return
			}
			files[i], prog[i] = f, 1
			if hit {
				st.Reused++
			}
			report()
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return st, ctx.Err()
	}
	if first != nil {
		return st, first
	}

	on(0.96, "Joining")
	list := filepath.Join(cache, fmt.Sprintf("list-%d.txt", time.Now().UnixNano()))
	defer os.Remove(list)
	var lb strings.Builder
	for _, f := range files {
		fmt.Fprintf(&lb, "file '%s'\n", strings.ReplaceAll(f, "'", `'\''`))
	}
	if err := os.WriteFile(list, []byte(lb.String()), 0o644); err != nil {
		return st, err
	}
	args := []string{"-v", "error", "-y"}
	if pr.Ext == "gif" {
		args = append(args, "-f", "concat", "-safe", "0", "-i", list, "-filter_complex", "[0:v]split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=3", "-loop", "0", "-f", "gif", tmp)
	} else {
		// audio inputs come first because the graph refers to them by number
		vi := 0
		if aArgs != nil {
			args = append(args, aArgs[:len(aArgs)-2]...)
			vi = strings.Count("\x00"+strings.Join(aArgs, "\x00"), "\x00-i\x00")
		}
		args = append(args, "-f", "concat", "-safe", "0", "-i", list)
		if aArgs != nil {
			args = append(args, aArgs[len(aArgs)-2:]...)
			args = append(args, "-map", fmt.Sprintf("%d:v", vi), "-map", "[aout]")
			if pr.Ext == "webm" {
				args = append(args, "-c:a", "libopus", "-b:a", "160k")
			} else {
				args = append(args, "-c:a", "aac", "-b:a", "192k")
			}
		} else {
			args = append(args, "-map", "0:v")
		}
		args = append(args, "-c:v", "copy")
		if pr.Ext == "webm" {
			args = append(args, "-f", "webm", tmp)
		} else {
			args = append(args, "-movflags", "+faststart", "-f", "mp4", tmp)
		}
	}
	if _, err := media.Run(ctx, "ffmpeg", args...); err != nil {
		return st, err
	}
	prune(cache, 4<<30)
	pruneScratch()
	return finish()
}

func segment(ctx context.Context, p *project.Project, out size, a, b float64, pr Preset, enc, cache string, on func(float64)) (string, bool, error) {
	g, err := video(p, out, a, b)
	if err != nil {
		return "", false, err
	}
	frames := int(math.Round((b - a) * p.FPS))
	ext := "mp4"
	pre, vf, ea := encArgs(enc, pr.CRF, pr.Speed)
	if pr.Ext == "webm" {
		ext, pre, vf = "webm", nil, ""
		ea = []string{"-c:v", "libvpx-vp9", "-crf", fmt.Sprint(pr.CRF), "-b:v", "0", "-row-mt", "1", "-deadline", "good", "-cpu-used", "4"}
	}
	if vf != "" {
		g[len(g)-1] += ";[vout]" + vf + "[venc]"
	}
	pad := "[vout]"
	if vf != "" {
		pad = "[venc]"
	}
	tail := append([]string{"-map", pad, "-an", "-frames:v", fmt.Sprint(frames), "-r", fpsArg(p.FPS)}, ea...)
	tail = append(tail, "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-color_range", "tv")
	if ext == "mp4" {
		tail = append(tail, "-g", "120", "-video_track_timescale", "90000")
	}
	tail = append(tail, "-threads", fmt.Sprint(max(2, runtime.NumCPU()/max(1, min(4, runtime.NumCPU()/3)))))

	h := sha1.New()
	fmt.Fprintln(h, "seg3", scene.Plain(strings.Join(g, "\x00")), tail)
	for _, l := range layers(p, a, b) {
		if l.m != nil {
			fmt.Fprintln(h, media.Key(l.m.Path))
		}
		if l.c.LUT != "" {
			fmt.Fprintln(h, media.Key(l.c.LUT))
		}
	}
	file := filepath.Join(cache, hex.EncodeToString(h.Sum(nil))+"."+ext)
	if st, err := os.Stat(file); err == nil && st.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(file, now, now)
		return file, true, nil
	}
	tmp := fmt.Sprintf("%s.%d.part", file, time.Now().UnixNano())
	args := append([]string{"-v", "error", "-y", "-progress", "pipe:1"}, pre...)
	args = append(args, g...)
	args = append(args, tail...)
	args = append(args, "-f", ext, tmp)
	err = media.Progress(ctx, args, b-a, on)
	if e := scene.Trouble(args); e != nil && ctx.Err() == nil {
		err = e // ffmpeg is content with a scene that stops halfway, and would hold its last picture
	}
	if err != nil {
		os.Remove(tmp)
		return "", false, fmt.Errorf("between %.2fs and %.2fs: %w", a, b, err)
	}
	return file, false, os.Rename(tmp, file)
}

func prune(dir string, limit int64) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fi struct {
		p string
		n int64
		t time.Time
	}
	var fs []fi
	total := int64(0)
	for _, e := range es {
		i, err := e.Info()
		if err != nil {
			continue
		}
		if strings.HasSuffix(e.Name(), ".part") && time.Since(i.ModTime()) > 24*time.Hour {
			os.Remove(filepath.Join(dir, e.Name()))
			continue
		}
		fs = append(fs, fi{filepath.Join(dir, e.Name()), i.Size(), i.ModTime()})
		total += i.Size()
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t.Before(fs[j].t) })
	for _, f := range fs {
		if total <= limit || time.Since(f.t) < time.Hour {
			return
		}
		os.Remove(f.p)
		total -= f.n
	}
}

// Frame renders one exact frame to a PNG or JPEG.
func Frame(ctx context.Context, p *project.Project, t float64, short int, out string) error {
	if d := p.Duration(); t >= d {
		t = math.Max(0, d-p.Frame())
	}
	t = p.Snap(t)
	g, err := video(p, outSize(p, short), t, p.Snap(t+p.Frame()))
	if err != nil {
		return err
	}
	args := append([]string{"-v", "error", "-y"}, g...)
	g[len(g)-1] += ";[vout]scale=in_color_matrix=bt709:in_range=tv:out_range=pc,format=rgb24[pic]"
	args[len(args)-1] = g[len(g)-1]
	if strings.HasSuffix(strings.ToLower(out), ".png") {
		args = append(args, "-map", "[pic]", "-frames:v", "1", "-c:v", "png", "-f", "image2", out)
	} else {
		args = append(args, "-map", "[pic]", "-frames:v", "1", "-q:v", "3", "-c:v", "mjpeg", "-pix_fmt", "yuvj444p", "-f", "image2", out)
	}
	_, err = media.Run(ctx, "ffmpeg", args...)
	if e := scene.Trouble(args); err != nil && e != nil && ctx.Err() == nil {
		return e
	}
	return err
}

// Sheet renders several moments of the edit into one labelled picture.
func Sheet(ctx context.Context, p *project.Project, times []float64, out string) error {
	tmp, err := os.MkdirTemp("", "offcut-sheet")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	errs := make([]error, len(times))
	sem := make(chan struct{}, max(1, runtime.NumCPU()))
	var wg sync.WaitGroup
	for i, t := range times {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			errs[i] = Frame(ctx, p, t, 300, filepath.Join(tmp, fmt.Sprintf("%03d.png", i)))
			<-sem
		}()
	}
	wg.Wait()
	if i := slices.IndexFunc(errs, func(e error) bool { return e != nil }); i >= 0 {
		return errs[i]
	}
	return tile(ctx, tmp, times, out)
}

// SourceSheet does the same for a source file.
func SourceSheet(ctx context.Context, m *project.Media, times []float64, out string) error {
	tmp, err := os.MkdirTemp("", "offcut-sheet")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for i, t := range times {
		if _, err := media.Run(ctx, "ffmpeg", "-v", "error", "-y", "-ss", fmt.Sprintf("%.3f", t), "-i", "file:"+m.Path, "-frames:v", "1", "-vf", "scale=-2:300,format=rgb24", filepath.Join(tmp, fmt.Sprintf("%03d.png", i))); err != nil {
			return err
		}
	}
	return tile(ctx, tmp, times, out)
}

func tile(ctx context.Context, dir string, times []float64, out string) error {
	cols := min(4, int(math.Ceil(math.Sqrt(float64(len(times))))))
	if len(times) <= 3 {
		cols = len(times)
	}
	rows := (len(times) + cols - 1) / cols
	font, err := labelFont()
	if err != nil {
		return err
	}
	var f []string
	for i, t := range times {
		f = append(f, fmt.Sprintf("drawtext=fontfile='%s':text='%.2fs':fontsize=22:fontcolor=white:box=1:boxcolor=black@0.75:boxborderw=6:x=8:y=8:enable='eq(n,%d)'", font, t, i))
	}
	f = append(f, fmt.Sprintf("tile=%dx%d:padding=6:color=0x222222", cols, rows))
	_, err = media.Run(ctx, "ffmpeg", "-v", "error", "-y", "-framerate", "1", "-i", filepath.Join(dir, "%03d.png"), "-vf", strings.Join(f, ","), "-frames:v", "1", "-q:v", "4", "-f", "image2", out)
	return err
}

func HasFFmpeg() bool {
	_, e1 := exec.LookPath(media.Tool("ffmpeg"))
	_, e2 := exec.LookPath(media.Tool("ffprobe"))
	return e1 == nil && e2 == nil
}

// pruneScratch clears generated masks, titles and graphic frames not used for a few days.
func pruneScratch() {
	d := filepath.Join(media.CacheDir(), "text")
	es, _ := os.ReadDir(d)
	for _, e := range es {
		if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > 72*time.Hour {
			os.RemoveAll(filepath.Join(d, e.Name()))
		}
	}
}
