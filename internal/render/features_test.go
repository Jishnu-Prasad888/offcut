package render

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"offcut/internal/graphic"
	"offcut/internal/project"
)

func init() { project.Template, project.CheckSVG = graphic.Find, graphic.Check }

// still renders the frame at t and returns a function reading RGB at fractions of the picture.
func (e env) still(t float64) func(x, y float64) [3]float64 {
	e.Helper()
	p, _ := e.s.Get()
	out := filepath.Join(e.dir, "still.png")
	if err := Frame(ctx, p, t, 0, out); err != nil {
		e.Fatal(err)
	}
	b := ff(e.T, "-i", out, "-vf", "format=rgb24", "-f", "rawvideo", "-")
	return func(x, y float64) [3]float64 {
		i := (int(y*float64(p.Height))*p.Width + int(x*float64(p.Width))) * 3
		return [3]float64{float64(b[i]), float64(b[i+1]), float64(b[i+2])}
	}
}

func (e env) near(what string, got [3]float64, r, g, b, tol float64) {
	e.Helper()
	if math.Abs(got[0]-r) > tol || math.Abs(got[1]-g) > tol || math.Abs(got[2]-b) > tol {
		e.Errorf("%s: got %v, want %v %v %v", what, got, r, g, b)
	}
}

func (e env) fill(hex, track string, at, d float64, set map[string]any) string {
	e.Helper()
	s := map[string]any{"fill": hex}
	for k, v := range set {
		s[k] = v
	}
	return e.do(project.Op{Op: "color.add", At: &at, Duration: &d, Track: track, Set: s})[0][0]
}

func TestGreenScreen(t *testing.T) {
	e := setup(t)
	f := filepath.Join(e.dir, "g.mp4")
	ff(t, "-f", "lavfi", "-i", "color=0x18b04a:s=1280x720:r=30:d=1", "-vf", "drawbox=x=480:y=200:w=320:h=320:color=0xc88060:t=fill,drawbox=x=480:y=530:w=320:h=190:color=0x34508c:t=fill,scale=out_color_matrix=bt709,format=yuv420p", "-c:v", "libx264", "-crf", "10", f)
	e.fill("#2040c0", "V1", 0, 1, nil)
	e.do(project.Op{Op: "clip.add", Media: e.imp(f), Track: "V2", At: project.F(0), Set: map[string]any{"key.on": true, "key.color": "#18b04a"}})
	px := e.still(0.5)
	e.near("backdrop shows through the green", px(0.1, 0.5), 32, 64, 192, 6)
	e.near("a blue shirt stays solid", px(0.5, 0.88), 52, 80, 140, 8)
	e.near("the subject keeps its colour", px(0.5, 0.5), 200, 128, 96, 8)
}

func TestKeyframes(t *testing.T) {
	e := setup(t)
	F := project.F
	id := e.fill("#ffffff", "V1", 0, 4, map[string]any{"scale": 0.2})
	e.do(project.Op{Op: "keys.set", ID: id, Kind: "x", Keys: []project.Key{{T: 1, V: -0.3, Ease: "linear"}, {T: 3, V: 0.3}}},
		project.Op{Op: "keys.set", ID: id, Kind: "opacity", Keys: []project.Key{{T: 0, V: 1, Ease: "hold"}, {T: 2, V: 1, Ease: "linear"}, {T: 3, V: 0.2}}},
		project.Op{Op: "keys.set", ID: id, Kind: "scale", Keys: []project.Key{{T: 0, V: 0.2, Ease: "hold"}, {T: 3.5, V: 0.8}}})
	for _, c := range []struct{ t, x, v float64 }{{0.5, 0.2, 255}, {2, 0.5, 255}, {2.5, 0.65, 153}, {3.2, 0.8, 51}} {
		px := e.still(c.t)
		e.near("box", px(c.x, 0.5), c.v, c.v, c.v, 8)
		if p := px(c.x-0.14, 0.5); p[0] > 12 {
			e.Errorf("at %v the box is too wide or misplaced: %v", c.t, p)
		}
	}
	e.near("grown at the end", e.still(3.8)(0.5, 0.15), 51, 51, 51, 8)
	// the same moment must look the same inside a long export
	out, _ := e.export("standard")
	if l := lumas(t, out, 0.63); math.Abs(l[75]-147) > 8 {
		t.Errorf("export at 2.5s: %v", l[75])
	}
	_ = F
}

func TestVolumeKeyframesAndDirection(t *testing.T) {
	e := setup(t)
	F := project.F
	m := e.imp(e.counter("a.mp4", 30))
	id := e.do(project.Op{Op: "clip.add", Media: m, In: F(1), Out: F(3)})[0][0]
	e.do(project.Op{Op: "clip.set", ID: id, Set: map[string]any{"reverse": true}},
		project.Op{Op: "keys.set", ID: id, Kind: "volume", Keys: []project.Key{{T: 0, V: 0, Ease: "hold"}, {T: 1, V: 1}}})
	fr := e.do(project.Op{Op: "clip.freeze", ID: id, At: F(1), Duration: F(1)})[0]
	out, _ := e.export("standard")
	got := lumas(t, out, 0.5)
	if len(got) != 90 {
		t.Fatal(len(got), fr)
	}
	for i, v := range got {
		n := 89 - i // backwards from source frame 89
		if i >= 30 && i < 60 {
			n = 59
		} else if i >= 60 {
			n = 89 - (i - 30)
		}
		if math.Abs(v-lum(n)) > 2.5 {
			t.Errorf("frame %d: %v, want source frame %d (%v)", i, v, n, lum(n))
		}
	}
	// single frames of a backwards clip, which agents look at
	for at, n := range map[float64]int{0: 89, 2.5: 44, 2.9: 32} {
		if v := e.still(at)(0.5, 0.5)[0]*219/255 + 16; math.Abs(v-lum(n)) > 3.5 {
			t.Errorf("still at %v: %v, want %v", at, v, lum(n))
		}
	}
	level := func(ss string) int {
		b := ff(t, "-ss", ss, "-t", "0.4", "-i", out, "-vn", "-ac", "1", "-f", "s16le", "-")
		m := 0
		for i := 0; i+1 < len(b); i += 2 {
			v := int(int16(uint16(b[i]) | uint16(b[i+1])<<8))
			m = max(m, v, -v)
		}
		return m
	}
	if a, b, c := level("0.3"), level("1.3"), level("2.3"); a > 60 || b > 60 || c < 2000 {
		t.Errorf("sound levels %d %d %d; want silent, silent (frozen), loud", a, b, c)
	}
}

func TestMaskCropBlendAdjust(t *testing.T) {
	e := setup(t)
	e.fill("#406080", "V1", 0, 9, nil)
	at := 0.0
	add := func(set map[string]any) { e.fill("#c08040", "V2", at, 1, set); at++ }
	add(map[string]any{"mask.shape": "ellipse", "mask.w": 0.5, "mask.h": 0.5})
	add(map[string]any{"mask.shape": "rectangle", "mask.w": 0.5, "mask.h": 0.5, "mask.invert": true})
	add(map[string]any{"crop.left": 0.5})
	add(map[string]any{"blend": "multiply"})
	add(map[string]any{"blend": "screen", "opacity": 0.5})
	add(map[string]any{"blend": "add", "scale": 0.5})
	px := e.still(0.5)
	e.near("inside ellipse", px(0.5, 0.5), 192, 128, 64, 5)
	e.near("outside ellipse", px(0.28, 0.3), 64, 96, 128, 5)
	px = e.still(1.5)
	e.near("inverted, inside", px(0.5, 0.5), 64, 96, 128, 5)
	e.near("inverted, outside", px(0.1, 0.1), 192, 128, 64, 5)
	px = e.still(2.5)
	e.near("cropped side", px(0.3, 0.5), 64, 96, 128, 5)
	e.near("kept side", px(0.7, 0.5), 192, 128, 64, 5)
	e.near("multiply", e.still(3.5)(0.5, 0.5), 48, 48, 32, 5)
	e.near("screen at half", e.still(4.5)(0.5, 0.5), (64+208)/2, (96+176)/2, (128+160)/2, 6)
	px = e.still(5.5)
	e.near("add", px(0.5, 0.5), 255, 224, 192, 6)
	e.near("add, outside the clip", px(0.1, 0.1), 64, 96, 128, 5)
	e.do(project.Op{Op: "adjust.add", At: project.F(7), Duration: project.F(1), Set: map[string]any{"color.brightness": 0.5, "opacity": 0.5}})
	e.near("adjusted", e.still(7.5)(0.5, 0.5), 48, 72, 96, 5)
	e.near("before it", e.still(6.5)(0.5, 0.5), 64, 96, 128, 5)
}

func TestEffects(t *testing.T) {
	e := setup(t)
	type want struct {
		x, y, r, g, b, tol float64
	}
	img := filepath.Join(e.dir, "i.png") // left half dark red, right half light grey
	ff(t, "-f", "lavfi", "-i", "color=0xa02010:s=320x180", "-vf", "format=rgb24,drawbox=x=160:y=0:w=160:h=180:color=0xc0c0c0:t=fill", "-frames:v", "1", img)
	m := e.imp(img)
	at := 0.0
	for _, c := range []struct {
		kind string
		amt  float64
		w    []want
	}{
		{"sharpen", 0.5, []want{{0.2, 0.5, 160, 32, 16, 5}}}, {"glow", 0.5, []want{{0.05, 0.5, 168, 32, 16, 9}}}, {"grain", 0.5, []want{{0.2, 0.5, 160, 32, 16, 70}}},
		{"vignette", 1, []want{{0.51, 0.5, 192, 192, 192, 6}, {0.99, 0.02, 12, 12, 12, 14}}}, {"rgb-split", 1, []want{{0.2, 0.5, 160, 32, 16, 5}}},
		{"glitch", 1, nil}, {"pixelate", 0.5, []want{{0.2, 0.5, 160, 32, 16, 6}}}, {"scanlines", 0.5, nil}, {"mirror", 1, []want{{0.8, 0.5, 160, 32, 16, 5}}},
		{"posterize", 1, []want{{0.8, 0.5, 255, 255, 255, 4}, {0.2, 0.5, 255, 0, 0, 5}}}, {"invert", 1, []want{{0.2, 0.5, 95, 223, 239, 5}}}, {"duotone", 1, []want{{0.8, 0.5, 202, 137, 101, 6}}},
		{"shadow", 0.8, nil}, {"shake", 1, nil},
	} {
		set := map[string]any{}
		if c.kind == "shadow" {
			set["scale"] = 0.5
		}
		id := e.do(project.Op{Op: "clip.add", Media: m, At: &at, Duration: project.F(1), Set: set})[0][0]
		e.do(project.Op{Op: "effect.add", ID: id, Kind: c.kind, Set: map[string]any{"amount": c.amt}})
		px := e.still(at + 0.5)
		for _, w := range c.w {
			e.near(c.kind, px(w.x, w.y), w.r, w.g, w.b, w.tol)
		}
		at++
	}
	id := e.do(project.Op{Op: "clip.add", Media: m, At: &at, Duration: project.F(1)})[0][0]
	for _, k := range project.Effects[:12] {
		e.do(project.Op{Op: "effect.add", ID: id, Kind: k})
	}
	if _, st := e.export("draft"); st.Pieces == 0 {
		t.Fatal(st)
	}
}

// Effects must leave see-through parts see-through.
func TestEffectsKeepTransparency(t *testing.T) {
	e := setup(t)
	img := filepath.Join(e.dir, "i.png")
	ff(t, "-f", "lavfi", "-i", "color=0xa02010:s=320x180,format=rgba,geq=r='r(X,Y)':g='g(X,Y)':b='b(X,Y)':a='255*lt(X,160)'", "-frames:v", "1", img)
	m := e.imp(img)
	e.fill("#2040c0", "V1", 0, 12, nil)
	at := 0.0
	for _, k := range project.Effects[:12] {
		if k == "mirror" || k == "glitch" || k == "rgb-split" {
			continue // these move transparent parts on purpose
		}
		id := e.do(project.Op{Op: "clip.add", Media: m, Track: "V2", At: &at, Duration: project.F(1)})[0][0]
		e.do(project.Op{Op: "effect.add", ID: id, Kind: k})
		e.near(k, e.still(at+0.5)(0.8, 0.5), 32, 64, 192, 6)
		at++
	}
}

func TestNewTransitions(t *testing.T) {
	for kind, want := range map[string][2]float64{"slide-down": {-1, -1}, "push-left": {-1, -1}, "push-up": {-1, -1}, "circle": {50, 200}, "flash": {255, 255}, "blur": {125, 125}, "spin": {-1, -1}} {
		e := setup(t)
		e.fill("#323232", "V1", 0, 2, nil)
		id := e.fill("#c8c8c8", "V1", 2, 2, nil)
		e.do(project.Op{Op: "transition.set", ID: id, Kind: kind, Duration: project.F(1)})
		if want[0] >= 0 {
			px := e.still(2.5)
			e.near(kind+" corner", px(0.03, 0.05), want[0], want[0], want[0], 8)
			e.near(kind+" centre", px(0.5, 0.5), want[1], want[1], want[1], 8)
		}
		e.near(kind+" before", e.still(1.9)(0.5, 0.5), 50, 50, 50, 5)
		e.near(kind+" after", e.still(3.2)(0.03, 0.05), 200, 200, 200, 5)
		if out, _ := e.export("draft"); len(lumas(t, out, 0.5)) != 120 {
			t.Error(kind, "wrong length")
		}
	}
}

func TestGraphicsAnimate(t *testing.T) {
	e := setup(t)
	F := project.F
	e.do(project.Op{Op: "graphic.add", At: F(0), Duration: F(4), Text: `<svg viewBox="0 0 {{w}} {{h}}"><rect width="0" height="{{h}}" fill="{{c|#ff0000}}"><animate attributeName="width" values="0;{{w}}" begin="1s" dur="{{end-2}}" fill="freeze"/></rect></svg>`, Values: map[string]string{"c": "#00ff00"}})
	e.near("not started", e.still(0.5)(0.05, 0.5), 0, 0, 0, 4)
	px := e.still(2)
	e.near("half way, covered", px(0.45, 0.5), 0, 255, 0, 8)
	e.near("half way, not yet", px(0.55, 0.5), 0, 0, 0, 4)
	e.near("done", e.still(3.5)(0.95, 0.5), 0, 255, 0, 8)
	t0 := time.Now()
	p, _ := e.s.Get()
	q := p.Clone()
	q.Width, q.Height = 1920, 1080
	if _, err := Export(ctx, q, Job{Preset: "standard", Out: filepath.Join(e.dir, "g.mp4"), CacheIn: e.s.Dir}, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("4s of 1080p animated graphic took %.1fs", time.Since(t0).Seconds())
}

func TestCrop(t *testing.T) {
	if v := maskValue(&project.Clip{Crop: project.Crop{Left: 0.25}, Mask: project.Mask{Shape: "none"}}, 20, 50, 100, 100); v != 0 {
		t.Fatal(v)
	}
}

func TestTone(t *testing.T) {
	e := setup(t)
	f := filepath.Join(e.dir, "g.png")
	ff(t, "-f", "lavfi", "-i", "color=0x404040:s=320x180,format=rgb24", "-frames:v", "1", f)
	m := e.imp(f)
	for i, c := range []struct {
		k       string
		v, want float64
	}{{"color.gamma", 2, 128}, {"color.shadows", 0.5, 96}, {"color.highlights", -1, 62}, {"color.hue", 90, 64}} {
		at := float64(i)
		e.do(project.Op{Op: "clip.add", Media: m, At: &at, Duration: project.F(1), Set: map[string]any{c.k: c.v}})
		e.near(c.k, e.still(at)(0.5, 0.5), c.want, c.want, c.want, 4)
	}
}

// Upper tracks and adjustments must be on the right frame too, wherever a piece starts.
func TestUpperTracksAreFrameExact(t *testing.T) {
	for _, fps := range []float64{30, 29.97, 24} {
		e := setup(t)
		F := project.F
		e.do(project.Op{Op: "project.set", Set: map[string]any{"fps": fps}})
		m := e.imp(e.counter("a.mp4", 30))
		e.fill("#000000", "V1", 0, 7, nil)
		fr := func(n int) float64 { return float64(n) / fps }
		id := e.do(project.Op{Op: "clip.add", Media: m, Track: "V2", At: F(fr(7)), In: F(1), Out: F(5), Set: map[string]any{"opacity": 0.999}})[0][0]
		// cut it at odd places so pieces start mid-clip
		for _, n := range []int{23, 24, 61} {
			e.do(project.Op{Op: "clip.split", All: true, At: F(fr(n))})
		}
		_ = id
		a := e.do(project.Op{Op: "adjust.add", At: F(fr(80)), Duration: F(fr(17)), Set: map[string]any{"color.brightness": 0.0}})[0][0]
		out, _ := e.export("standard")
		got := lumas(t, out, 0.5)
		p, _ := e.s.Get()
		_, k := p.FindClip(a)
		from, to := int(math.Round(k.Start*fps)), int(math.Round(k.End()*fps))
		bad := 0
		for i, v := range got {
			want := 16.0
			if n := i - 7; n >= 0 && float64(n)/fps < 3.95 && !(i >= from && i < to) {
				want = lum(30 + int(math.Floor(float64(n)*30/fps+0.5)))
				if fps != 30 { // resampled: allow either neighbour
					for _, o := range []float64{-0.5, 0, 0.5, 1} {
						if x := lum(30 + int(math.Floor(float64(n)*30/fps+o))); math.Abs(v-x) < math.Abs(v-want) {
							want = x
						}
					}
				}
			} else if n >= 0 && float64(n)/fps >= 3.95 {
				continue
			}
			if math.Abs(v-want) > 4 {
				if bad++; bad < 5 {
					t.Errorf("%v fps, frame %d: %v want %v", fps, i, v, want)
				}
			}
		}
		// every single frame inside the adjustment must be adjusted when looked at alone
		for i := from; i < to; i += 5 {
			if v := e.still(float64(i)/fps)(0.5, 0.5)[0]; v > 6 {
				t.Errorf("%v fps, still %d escaped the adjustment: %v", fps, i, v)
			}
		}
	}
}
