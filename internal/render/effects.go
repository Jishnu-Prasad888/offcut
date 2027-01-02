package render

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"offcut/internal/graphic"
	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/scene"
)

// The preview draws the same effects in frontend/src/gl.ts. Change both together.

func rgbOf(hex string) (r, g, b float64) {
	if len(hex) != 7 {
		return 0, 0, 0
	}
	v, _ := strconv.ParseUint(hex[1:], 16, 32)
	return float64(v >> 16), float64(v >> 8 & 255), float64(v & 255)
}

// chromaKey removes one colour. The colour is handed over as BT.709 U and V so
// the maths does not depend on how ffmpeg would convert it.
func (g *graph) chromaKey(k *chain, c project.ChromaKey) {
	r, gr, b := rgbOf(c.Color)
	U := 128 + (-0.114572*r-0.385428*gr+0.5*b)*224/255
	V := 128 + (0.5*r-0.454153*gr-0.045847*b)*224/255
	if k.rgb {
		k.add("scale=out_color_matrix=bt709:out_range=tv")
		k.rgb = false
	}
	k.add("format=yuva444p", fmt.Sprintf("chromakey=color=0x80%02x%02x:similarity=%.4f:blend=%.4f:yuv=1", int(math.Round(U)), int(math.Round(V)), math.Max(0.00001, c.Similarity), c.Smooth))
	if c.Spill > 0 {
		k.add("scale=in_color_matrix=bt709:in_range=tv", "format=rgba")
		k.rgb = true
		if b > gr {
			k.add(fmt.Sprintf("despill=type=blue:mix=0.5:expand=0:green=0:blue=-%.4f", c.Spill))
		} else {
			k.add(fmt.Sprintf("despill=type=green:mix=0.5:expand=0:green=-%.4f:blue=0", c.Spill))
		}
	}
}

// Noise is a repeatable pseudo-random number, the same here and in the preview.
func Noise(n float64) float64 { v := math.Sin(n*127.1+11.7) * 43758.5453; return v - math.Floor(v) }

func (g *graph) effect(k *chain, e project.Effect, i int, u float64, w, h int, local, dur float64) error {
	a := e.Amount
	switch e.Type {
	case "sharpen":
		s := a * 1.5
		n := int(math.Round(s * 1e4)) // whole numbers, because newer ffmpeg versions drop the decimals
		m := fmt.Sprintf("0 %d 0 %d %d %d 0 %d 0", -n, -n, 10000+4*n, -n, -n)
		k.add(fmt.Sprintf("convolution=0m='%[1]s':1m='%[1]s':2m='%[1]s':0rdiv=0.0001:1rdiv=0.0001:2rdiv=0.0001", m))
	case "pixelate":
		n := max(1, int(math.Round(a*80*u)))
		k.add(fmt.Sprintf("pixelize=w=%d:h=%d:mode=avg", n, n))
	case "rgb-split":
		n := min(255, int(math.Round(a*30*u)))
		k.add(fmt.Sprintf("rgbashift=rh=-%d:bh=%d:edge=smear", n, n))
	case "glitch":
		id := "rgbashift@" + g.label()
		val := func(t float64) int {
			n := math.Floor(t*12) + float64(i)*37
			if Noise(n) < 0.55 {
				return 0
			}
			return max(-255, min(255, int(math.Round((Noise(n+0.5)*2-1)*a*90*u))))
		}
		cmd, err := g.command(local, dur, id, func(t float64) string {
			n := val(t + 1e-6)
			return fmt.Sprintf("@ rh %d, @ gv %d, @ bh %d", n, n/6, -n)
		})
		if err != nil {
			return err
		}
		k.add(cmd, id+"=edge=wrap")
	case "posterize":
		n := math.Round(16 - a*14)
		f := fmt.Sprintf("round(val/255*%.0f)/%.0f*255", n-1, n-1)
		k.add(fmt.Sprintf("lutrgb=r='%[1]s':g='%[1]s':b='%[1]s'", f))
	case "invert":
		f := fmt.Sprintf("val+(255-2*val)*%.4f", a)
		k.add(fmt.Sprintf("lutrgb=r='%[1]s':g='%[1]s':b='%[1]s'", f))
	case "duotone":
		c1, c2 := e.Color, e.Color2
		if c1 == "" {
			c1 = "#2b1055"
		}
		if c2 == "" {
			c2 = "#ffb36b"
		}
		r1, g1, b1 := rgbOf(c1)
		r2, g2, b2 := rgbOf(c2)
		x, y := k.split()
		z := g.label()
		g.filt = append(g.filt, fmt.Sprintf("[%s]colorchannelmixer=rr=.213:rg=.715:rb=.072:gr=.213:gg=.715:gb=.072:br=.213:bg=.715:bb=.072,lutrgb=r='%g+(%g)*val/255':g='%g+(%g)*val/255':b='%g+(%g)*val/255'[%s]", y, r1, r2-r1, g1, g2-g1, b1, b2-b1, z))
		k.join(fmt.Sprintf("blend=all_mode=normal:all_opacity=%.4f", a), z, x)
	case "grain":
		n := int(math.Round(a * 70))
		k.toYUV(true)
		k.add(fmt.Sprintf("noise=c0s=%d:c0f=t", n))
		k.toRGB()
	case "glow":
		x, y := k.split()
		z := g.label()
		f := "clip((val-110)*1.75,0,255)"
		g.filt = append(g.filt, fmt.Sprintf("[%s]lutrgb=r='%[2]s':g='%[2]s':b='%[2]s',gblur=sigma=%.3f:steps=2:planes=7[%s]", y, f, 22*u, z))
		k.join(fmt.Sprintf("blend=c0_mode=screen:c1_mode=screen:c2_mode=screen:c3_mode=normal:all_opacity=%.4f", a), x, z) // opacity fades towards the first input
	case "mirror":
		x, y := k.split()
		l, r := g.label(), g.label()
		half := w / 2
		g.filt = append(g.filt, fmt.Sprintf("[%s]crop=%d:%d:0:0[%s]", x, half, h, l), fmt.Sprintf("[%s]crop=%d:%d:0:0,hflip[%s]", y, w-half, h, r))
		k.join("hstack", l, r)
	case "vignette", "scanlines":
		f, err := patternFile(e.Type, a, w, h, u)
		if err != nil {
			return err
		}
		p := g.label()
		g.filt = append(g.filt, fmt.Sprintf("[%d:v:0]trim=end_frame=1,format=gbrap[%s]", g.input("-i", "file:"+f), p))
		s := k.flush()
		k.join("blend=c0_mode=multiply:c1_mode=multiply:c2_mode=multiply:c3_mode=normal", s, p) // alpha comes from the first input
	}
	return nil
}

// multiplyAlpha takes a grey picture and multiplies it into the layer's transparency.
func (g *graph) multiplyAlpha(k *chain, grey string, has bool) {
	k.toRGB()
	if !has {
		s := k.flush()
		k.join("alphamerge", s, grey)
		return
	}
	x, y := k.split()
	al, m := g.label(), g.label()
	g.filt = append(g.filt, fmt.Sprintf("[%s]alphaextract,format=gray[%s]", y, al), fmt.Sprintf("[%s][%s]blend=all_mode=multiply[%s]", al, grey, m))
	k.join("alphamerge", x, m)
}

// shadow puts a soft copy of the layer's shape behind it.
func (g *graph) shadow(k *chain, e project.Effect, u float64, w, h int) (int, int) {
	k.toRGB()
	col := e.Color
	if col == "" {
		col = "#000000"
	}
	r, gr, b := rgbOf(col)
	m, o := ev(70*u), int(math.Round(12*u))
	x, y := k.split()
	s, t := g.label(), g.label()
	W, H := w+2*m, h+2*m
	g.filt = append(g.filt,
		fmt.Sprintf("[%s]format=rgba,pad=%d:%d:%d:%d:color=black@0,format=gbrap,gblur=sigma=%.3f:steps=2,lutrgb=r=%g:g=%g:b=%g:a='val*%.4f',format=rgba[%s]", y, W, H, m+o, m+o, 16*u, r, gr, b, e.Amount, s),
		fmt.Sprintf("[%s]format=rgba,pad=%d:%d:%d:%d:color=black@0[%s]", x, W, H, m, m, t))
	k.join("overlay=0:0:format=rgb", s, t)
	return W, H
}

func cacheFile(ext string, key ...any) (string, bool, error) {
	s := sha1.Sum([]byte(fmt.Sprintln(key...)))
	d := filepath.Join(media.CacheDir(), "text")
	p := filepath.Join(d, hex.EncodeToString(s[:])+ext)
	if st, err := os.Stat(p); err == nil && st.Size() > 0 {
		return p, true, nil
	}
	return p, false, os.MkdirAll(d, 0o755)
}

func savePNG(p string, im image.Image) error {
	f, err := os.CreateTemp(filepath.Dir(p), "t")
	if err != nil {
		return err
	}
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, im)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), p)
}

func smooth(a, b, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-a)/(b-a)))
	return t * t * (3 - 2*t)
}

func patternFile(kind string, a float64, w, h int, u float64) (string, error) {
	p, hit, err := cacheFile(".png", "pattern1", kind, a, w, h, u)
	if hit || err != nil {
		return p, err
	}
	im := image.NewGray(image.Rect(0, 0, w, h))
	per := max(2, int(math.Round(4*u)))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := 1.0
			if kind == "vignette" {
				dx, dy := (float64(x)+0.5)/float64(w)-0.5, (float64(y)+0.5)/float64(h)-0.5
				v = 1 - a*smooth(0.3, 1.05, math.Hypot(dx, dy)*math.Sqrt2)
			} else if y%per < per/2 {
				v = 1 - a*0.6
			}
			im.Pix[y*im.Stride+x] = uint8(math.Round(v * 255))
		}
	}
	return p, savePNG(p, im)
}

// MaskValue is how much of the picture shows at a point, given in px of a w by h picture.
func maskValue(c *project.Clip, x, y, w, h float64) float64 {
	v := 1.0
	if k := c.Crop; k.Left+k.Top+k.Right+k.Bottom > 0 {
		if x < k.Left*w || x > w-k.Right*w || y < k.Top*h || y > h-k.Bottom*h {
			return 0
		}
	}
	m := c.Mask
	if m.Shape == "none" {
		return v
	}
	r := -m.Rotation * math.Pi / 180
	dx, dy := x-w/2-m.X*w, y-h/2-m.Y*h
	dx, dy = dx*math.Cos(r)-dy*math.Sin(r), dx*math.Sin(r)+dy*math.Cos(r)
	hw, hh := m.W*w/2, m.H*h/2
	var d float64 // distance outside the edge, negative inside
	if m.Shape == "ellipse" {
		n := math.Hypot(dx/hw, dy/hh)
		d = (n - 1) * math.Min(hw, hh)
	} else {
		q := m.Radius * math.Min(hw, hh)
		ax, ay := math.Abs(dx)-hw+q, math.Abs(dy)-hh+q
		d = math.Hypot(math.Max(ax, 0), math.Max(ay, 0)) + math.Min(math.Max(ax, ay), 0) - q
	}
	f := math.Max(1, m.Feather*math.Min(w, h)*0.5)
	v = 1 - smooth(-f/2, f/2, d)
	if m.Invert {
		v = 1 - v
	}
	return v
}

func hasMask(c *project.Clip) bool {
	return c.Mask.Shape != "none" || c.Crop.Left+c.Crop.Top+c.Crop.Right+c.Crop.Bottom > 0
}

func maskFile(c *project.Clip, w, h int) (string, error) {
	if !hasMask(c) {
		return "", nil
	}
	p, hit, err := cacheFile(".png", "mask1", c.Mask, c.Crop, w, h)
	if hit || err != nil {
		return p, err
	}
	im := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.Pix[y*im.Stride+x] = uint8(math.Round(255 * maskValue(c, float64(x)+0.5, float64(y)+0.5, float64(w), float64(h))))
		}
	}
	return p, savePNG(p, im)
}

// PreviewMask is the same mask as a see-through picture, for the preview.
func PreviewMask(m project.Mask, cr project.Crop, w, h int) (string, error) {
	c := &project.Clip{Mask: m, Crop: cr}
	p, hit, err := cacheFile(".png", "pmask1", m, cr, w, h)
	if hit || err != nil {
		return p, err
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetNRGBA(x, y, color.NRGBA{255, 255, 255, uint8(math.Round(255 * maskValue(c, float64(x)+0.5, float64(y)+0.5, float64(w), float64(h))))})
		}
	}
	return p, savePNG(p, im)
}

// discFile is the white circle behind the circle transition.
func discFile() (string, error) {
	const n = 1024
	p, hit, err := cacheFile(".png", "disc1", n)
	if hit || err != nil {
		return p, err
	}
	im := image.NewGray(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			d := math.Hypot(float64(x)+0.5-n/2, float64(y)+0.5-n/2)
			im.Pix[y*im.Stride+x] = uint8(255 * (1 - smooth(n/2-2, n/2, d)))
		}
	}
	return p, savePNG(p, im)
}

// graphic writes the frames of an SVG and adds them as an input. still is true
// when nothing moves in this stretch.
func (g *graph) graphic(c *project.Clip, local, dur float64, w, h int) (idx int, still bool, spread string, err error) {
	if graphic.IsScene(c.Graphic.SVG) {
		a, err := scene.Input(g.p, c, local, dur, w, h)
		if err != nil {
			return 0, false, "", err
		}
		return g.input(a...), false, "", nil
	}
	W, H := float64(g.out.W), float64(g.out.H)
	u := math.Min(W, H) / 1080
	end := c.Graphic.Length
	if end == 0 {
		end = c.Duration
	}
	src, err := graphic.Fill(c.Graphic.SVG, c.Graphic.Values, W/u, H/u, end)
	if err != nil {
		return 0, false, "", err
	}
	doc, err := graphic.Parse(src)
	if err != nil {
		return 0, false, "", err
	}
	t0 := c.In + local
	n := int(math.Round(dur * g.fps))
	if !doc.Animated || (!doc.Loops && t0 >= doc.Until) || n <= 1 {
		f, err := textFile(doc.Frame(t0+1e-6, w, h), ".svg")
		return g.input("-i", "file:"+f), true, "", err
	}
	// Frames that stay the same are drawn once and held: drawing is the slow part.
	// holds says how far the count of drawn frames falls behind, from which one on.
	type hold struct{ from, late int }
	frames, holds := []string{}, []hold{{0, 0}}
	for i := 0; i < n; i++ {
		// a hair past the frame time, so a step at exactly this moment has happened
		f := doc.Frame(t0+float64(i)/g.fps+1e-6, w, h)
		if i > 0 && f == frames[len(frames)-1] {
			continue
		}
		if late := i - len(frames); late != holds[len(holds)-1].late {
			holds = append(holds, hold{len(frames), late})
		}
		frames = append(frames, f)
	}
	d, hit, err := cacheFile("", "svgseq2", src, w, h, t0, n, g.fps)
	if err != nil {
		return 0, false, "", err
	}
	if !hit {
		tmp, err := os.MkdirTemp(filepath.Dir(d), "seq")
		if err != nil {
			return 0, false, "", err
		}
		for i, f := range frames {
			if err := os.WriteFile(filepath.Join(tmp, fmt.Sprintf("%05d.svg", i)), []byte(f), 0o644); err != nil {
				return 0, false, "", err
			}
		}
		if err := os.Rename(tmp, d); err != nil {
			os.RemoveAll(tmp)
			if _, e := os.Stat(d); e != nil {
				return 0, false, "", err
			}
		}
	}
	if len(holds) > 1 {
		var late func(lo, hi int) string
		late = func(lo, hi int) string {
			if hi-lo == 1 {
				return fmt.Sprint(holds[lo].late)
			}
			m := (lo + hi) / 2
			return fmt.Sprintf("if(lt(N,%d),%s,%s)", holds[m].from, late(lo, m), late(m, hi))
		}
		spread = fmt.Sprintf("setpts='(N+%s)/(%s)/TB',fps=%s:start_time=0", late(0, len(holds)), fpsArg(g.fps), fpsArg(g.fps))
	}
	return g.input("-f", "image2", "-framerate", fpsArg(g.fps), "-start_number", "0", "-i", filepath.Join(d, "%05d.svg")), false, spread, nil
}
