package media

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"offcut/internal/project"
)

// samples decodes sound to mono 16-bit at the given rate.
func samples(ctx context.Context, m *project.Media, rate int) ([]float64, error) {
	if !m.HasAudio {
		return nil, fmt.Errorf("%s has no sound", m.Name)
	}
	b, err := Run(ctx, "ffmpeg", "-v", "error", "-i", "file:"+m.Path, "-vn", "-ac", "1", "-ar", fmt.Sprint(rate), "-f", "s16le", "-")
	if err != nil {
		return nil, err
	}
	o := make([]float64, len(b)/2)
	for i := range o {
		o[i] = float64(int16(binary.LittleEndian.Uint16(b[i*2:]))) / 32768
	}
	return o, nil
}

type Beats struct {
	BPM   float64   `json:"bpm"`
	Times []float64 `json:"times"` // source seconds
}

// FindBeats estimates the tempo from how the loudness jumps, then lays a steady
// grid where the jumps are strongest.
func FindBeats(ctx context.Context, m *project.Media) (Beats, error) {
	const rate, hop = 11025, 110 // about 100 steps a second
	x, err := samples(ctx, m, rate)
	if err != nil {
		return Beats{}, err
	}
	n := len(x) / hop
	if n < 300 {
		return Beats{}, fmt.Errorf("%s is too short to find a beat", m.Name)
	}
	env := make([]float64, n)
	low := 0.0
	prevA, prevB := 0.0, 0.0
	for i := range env { // follow the full sound and the bass separately
		a, b := 0.0, 0.0
		for _, v := range x[i*hop : (i+1)*hop] {
			low += 0.08 * (v - low)
			a += v * v
			b += low * low
		}
		la, lb := math.Log(1e-5+a/hop), math.Log(1e-5+b/hop)
		if i > 0 {
			env[i] = math.Max(0, la-prevA) + 1.5*math.Max(0, lb-prevB)
		}
		prevA, prevB = la, lb
	}
	mean := 0.0
	for _, v := range env {
		mean += v / float64(n)
	}
	if mean < 1e-3 {
		return Beats{}, fmt.Errorf("%s has no clear beat", m.Name)
	}
	step := float64(hop) / rate
	at := func(t float64) float64 { // strongest onset within 20 ms
		i, b := int(math.Round(t/step)), 0.0
		for d := -2; d <= 2; d++ {
			if i+d >= 0 && i+d < n {
				b = math.Max(b, env[i+d]*(1-0.12*math.Abs(float64(d))))
			}
		}
		return b
	}
	auto := func(lag float64) float64 {
		s, c := 0.0, 0
		for i := 0; ; i++ {
			j := float64(i) + lag
			k := int(j)
			if k+1 >= n {
				break
			}
			f := j - float64(k)
			s += env[i] * (env[k]*(1-f) + env[k+1]*f)
			c++
		}
		return s / float64(max(1, c))
	}
	best, bpm := 0.0, 120.0
	for b := 60.0; b <= 180; b += 0.5 {
		lag := 60 / b / step
		p := math.Exp(-0.5 * math.Pow(math.Log2(b/118)/0.7, 2)) // people hear tempo near 118
		if s := (auto(lag) + 0.5*auto(lag*2)) * p; s > best {
			best, bpm = s, b
		}
	}
	dur := float64(n) * step
	score, off, tempo := -1.0, 0.0, bpm
	for b := bpm - 1; b <= bpm+1; b += 0.05 { // fine tune tempo and phase together
		per := 60 / b
		for o := 0.0; o < per; o += 0.01 {
			s, c := 0.0, 0
			for t := o; t < dur; t += per {
				s += at(t)
				c++
			}
			if s /= float64(c); s > score {
				score, off, tempo = s, o, b
			}
		}
	}
	r := Beats{BPM: math.Round(tempo*10) / 10, Times: []float64{}}
	for t := off; t < dur; t += 60 / tempo {
		r.Times = append(r.Times, math.Round(t*1000)/1000)
	}
	return r, nil
}

// KeyColor looks round the edge of a frame for the screen behind the subject.
// It also says how strong the key must be to clear the screen's unevenness, and no more.
func KeyColor(ctx context.Context, m *project.Media, at float64) (string, float64, error) {
	const w, h = 64, 36
	b, err := Run(ctx, "ffmpeg", "-v", "error", "-ss", fmt.Sprintf("%.3f", at), "-i", "file:"+m.Path, "-frames:v", "1", "-vf", "scale=64:36:"+InMatrix(m)+",format=rgb24", "-f", "rawvideo", "-")
	if m.Kind == "image" {
		b, err = Run(ctx, "ffmpeg", "-v", "error", "-i", "file:"+m.Path, "-frames:v", "1", "-vf", "scale=64:36,format=rgb24", "-f", "rawvideo", "-")
	}
	if err != nil {
		return "", 0, err
	}
	if len(b) < w*h*3 {
		return "", 0, fmt.Errorf("could not read a frame of %s", m.Name)
	}
	type px struct{ r, g, b float64 }
	groups := map[int][]px{}
	total := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x > 8 && x < w-9 && y > 5 {
				continue // sides and top only; feet and desks are at the bottom
			}
			total++
			i := (y*w + x) * 3
			p := px{float64(b[i]), float64(b[i+1]), float64(b[i+2])}
			hi, lo := math.Max(p.r, math.Max(p.g, p.b)), math.Min(p.r, math.Min(p.g, p.b))
			if hi-lo < 40 || hi < 50 {
				continue
			}
			if p.g == hi && p.g > p.r*1.15 {
				groups[0] = append(groups[0], p)
			} else if p.b == hi && p.b > p.r*1.25 {
				groups[1] = append(groups[1], p)
			}
		}
	}
	g := groups[0]
	if len(groups[1]) > len(g) {
		g = groups[1]
	}
	if len(g) < total/4 {
		return "", 0, fmt.Errorf("no green or blue screen found at the edges of %s. Pick the colour yourself", m.Name)
	}
	med := func(f func(px) float64) int {
		v := make([]float64, len(g))
		for i, p := range g {
			v[i] = f(p)
		}
		sort.Float64s(v)
		return int(v[len(v)/2])
	}
	r, gr, bl := med(func(p px) float64 { return p.r }), med(func(p px) float64 { return p.g }), med(func(p px) float64 { return p.b })
	uv := func(r, g, b float64) (float64, float64) {
		return (-0.1146*r - 0.3854*g + 0.5*b) * 0.8784 / 255, (0.5*r - 0.4542*g - 0.0458*b) * 0.8784 / 255
	}
	u0, v0 := uv(float64(r), float64(gr), float64(bl))
	d := make([]float64, len(g))
	for i, p := range g {
		u, v := uv(p.r, p.g, p.b)
		d[i] = math.Hypot(u-u0, v-v0) / math.Sqrt2
	}
	sort.Float64s(d)
	sim := math.Max(0.07, math.Min(0.2, d[len(d)*95/100]*1.3+0.04))
	return fmt.Sprintf("#%02x%02x%02x", r, gr, bl), math.Round(sim*1000) / 1000, nil
}

// Average reports a frame's look: mean brightness, contrast and colour, for matching clips.
func Average(ctx context.Context, m *project.Media, at float64) (mean [3]float64, spread float64, err error) {
	args := []string{"-v", "error"}
	if m.Kind == "video" {
		args = append(args, "-ss", fmt.Sprintf("%.3f", at))
	}
	b, err := Run(ctx, "ffmpeg", append(args, "-i", "file:"+m.Path, "-frames:v", "1", "-vf", "scale=64:36:"+InMatrix(m)+",format=rgb24", "-f", "rawvideo", "-")...)
	if err != nil {
		return
	}
	n := float64(len(b) / 3)
	if n == 0 {
		return mean, 0, fmt.Errorf("could not read a frame of %s", m.Name)
	}
	sum, sq := 0.0, 0.0
	for i := 0; i+2 < len(b); i += 3 {
		y := 0.2126*float64(b[i]) + 0.7152*float64(b[i+1]) + 0.0722*float64(b[i+2])
		sum += y
		sq += y * y
		for c := range mean {
			mean[c] += float64(b[i+c]) / n
		}
	}
	return mean, math.Sqrt(math.Max(0, sq/n-sum/n*sum/n)), nil
}

// Processes are slow improvements that make a new file next to the project.
var Processes = map[string]string{
	"stabilize": "steadier picture", "smooth-slow": "extra in-between frames, for clean slow motion", "denoise-video": "less grain in dark footage", "upscale": "twice the size, sharpened",
}

func Process(ctx context.Context, m *project.Media, kind, dir string, on func(float64)) (string, error) {
	if _, ok := Processes[kind]; !ok || m.Kind != "video" {
		return "", fmt.Errorf("choose stabilize, smooth-slow, denoise-video or upscale, for a video")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := strings.TrimSuffix(filepath.Base(m.Path), filepath.Ext(m.Path))
	out := filepath.Join(dir, fmt.Sprintf("%s %s %s.mp4", base, kind, Key(m.Path)[:6]))
	if exists(out) {
		return out, nil
	}
	tmp, err := os.MkdirTemp("", "offcut-process")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	in := []string{"-v", "error", "-y", "-progress", "pipe:1", "-i", "file:" + m.Path}
	vf, half := "", 0.0
	switch kind {
	case "stabilize":
		trf := filepath.Join(tmp, "t.trf")
		half = 0.5
		if err := Progress(ctx, append(append([]string{}, in...), "-an", "-vf", "vidstabdetect=shakiness=6:accuracy=12:result="+trf, "-f", "null", "-"), m.Duration, func(f float64) { on(f * half) }); err != nil {
			if strings.Contains(err.Error(), "No such filter") {
				vf, half = "deshake=rx=32:ry=32", 0
				break
			}
			return "", err
		}
		vf = "vidstabtransform=input=" + trf + ":smoothing=20:optzoom=1:interpol=bicubic,unsharp=5:5:0.5:3:3:0"
	case "smooth-slow":
		vf = fmt.Sprintf("minterpolate=fps=%g:mi_mode=mci:mc_mode=aobmc:me_mode=bidir:vsbmc=1", math.Min(120, m.FPS*4))
	case "denoise-video":
		vf = "hqdn3d=4:3:6:4.5"
	case "upscale":
		vf = "scale=trunc(iw)*2:trunc(ih)*2:flags=lanczos,unsharp=5:5:0.6:3:3:0"
	}
	part := out + ".part"
	args := append(append([]string{}, in...), "-map", "0:v:0", "-map", "0:a:0?", "-vf", vf, "-c:v", "libx264", "-crf", "16", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "256k", "-movflags", "+faststart", "-f", "mp4", part)
	if err := Progress(ctx, args, m.Duration, func(f float64) { on(half + f*(1-half)) }); err != nil {
		os.Remove(part)
		return "", err
	}
	return out, os.Rename(part, out)
}

// ReadLUT loads a .cube file as RGBA bytes, red fastest, for the preview.
func ReadLUT(path string) (size int, data []byte, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, nil, fmt.Errorf("cannot open the LUT %s", path)
	}
	if len(b) > 32<<20 {
		return 0, nil, fmt.Errorf("that LUT is too large")
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l[0] == '#' {
			continue
		}
		if s, ok := strings.CutPrefix(l, "LUT_3D_SIZE"); ok {
			fmt.Sscan(s, &size)
			continue
		}
		var r, g, bl float64
		if n, _ := fmt.Sscan(l, &r, &g, &bl); n == 3 && (l[0] == '-' || l[0] == '.' || l[0] >= '0' && l[0] <= '9') {
			for _, v := range []float64{r, g, bl} {
				data = append(data, byte(math.Round(255*math.Max(0, math.Min(1, v)))))
			}
			data = append(data, 255)
		}
	}
	if size < 2 || size > 128 || len(data) != size*size*size*4 {
		return 0, nil, fmt.Errorf("%s is not a 3D .cube LUT", filepath.Base(path))
	}
	return size, data, nil
}
