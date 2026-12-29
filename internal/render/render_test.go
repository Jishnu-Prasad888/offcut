package render

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"offcut/internal/media"
	"offcut/internal/project"
)

var ctx = context.Background()

func ff(t *testing.T, a ...string) []byte {
	t.Helper()
	b, err := media.Run(ctx, "ffmpeg", append([]string{"-v", "error", "-y"}, a...)...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type env struct {
	*testing.T
	s   *project.Store
	dir string
}

func (e env) do(ops ...project.Op) [][]string {
	e.Helper()
	r, err := e.s.Apply(project.Actor{Name: "you"}, "", ops)
	if err != nil {
		e.Fatal(err)
	}
	return r.Created
}
func (e env) imp(path string) string {
	m, err := media.Probe(ctx, path)
	if err != nil {
		e.Fatal(err)
	}
	return e.do(project.Op{Op: "media.add", NewMedia: m})[0][0]
}

func setup(t *testing.T) env {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	s, err := project.Create(filepath.Join(dir, "p"), "p", 320, 180, 30)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return env{t, s, dir}
}

// each frame's brightness encodes its number, 7 levels apart from its neighbours
func lum(n int) float64 { return float64(20 + n*7%200) }

func (e env) counter(name string, fps int) string {
	p := filepath.Join(e.dir, name)
	ff(e.T, "-f", "lavfi", "-i", "color=gray:s=320x180:r="+itoa(fps)+":d=6,format=yuv420p,geq=lum='20+mod(N*7,200)':cb=128:cr=128", "-f", "lavfi", "-i", "sine=440:d=6:r=48000", "-c:v", "libx264", "-crf", "4", "-preset", "ultrafast", "-c:a", "aac", "-shortest", p)
	return p
}
func itoa(i int) string { return string(rune('0'+i/10)) + string(rune('0'+i%10)) }

func (e env) export(preset string) (string, Stats) {
	p, _ := e.s.Get()
	pr, _ := FindPreset(preset)
	out := filepath.Join(e.dir, "out."+pr.Ext)
	st, err := Export(ctx, p, Job{Preset: preset, Out: out, CacheIn: e.s.Dir}, nil)
	if err != nil {
		e.Fatal(err)
	}
	return out, st
}

// luma of a small patch for every frame, at x in 0..1 across the picture
func lumas(t *testing.T, file string, x float64) []float64 {
	b := ff(t, "-i", file, "-an", "-vf", "extractplanes=y,crop=16:16:"+itoa(int(x*304) / 100)[1:]+itoa(int(x*304)%100)+":80,scale=1:1:flags=area", "-f", "rawvideo", "-fps_mode", "passthrough", "-")
	o := make([]float64, len(b))
	for i := range b {
		o[i] = float64(b[i])*219/255 + 16 // ffmpeg hands grey out at full range
	}
	return o
}

func TestEveryFrameIsTheRightOne(t *testing.T) {
	e := setup(t)
	m := e.imp(e.counter("a.mp4", 30))
	F := project.F
	// 2s from 1s in, 1.5s from 3s in, then 1s at double speed from 0.5s in
	e.do(project.Op{Op: "clip.add", Media: m, In: F(1), Out: F(3)})
	e.do(project.Op{Op: "clip.add", Media: m, In: F(3), Out: F(4.5)})
	id := e.do(project.Op{Op: "clip.add", Media: m, In: F(0.5), Out: F(2.5)})[0][0]
	e.do(project.Op{Op: "clip.speed", ID: id, Value: F(2)})
	var want []float64
	for i := 0; i < 60; i++ {
		want = append(want, lum(30+i))
	}
	for i := 0; i < 45; i++ {
		want = append(want, lum(90+i))
	}
	for i := 0; i < 30; i++ {
		want = append(want, lum(15+2*i))
	}
	out, st := e.export("standard")
	got := lumas(t, out, 0.5)
	if len(got) != len(want) {
		t.Fatalf("%d frames, want %d", len(got), len(want))
	}
	bad := 0
	for i := range got {
		tol := 2.5
		if math.Abs(got[i]-want[i]) > tol {
			bad++
			t.Logf("frame %d: %v want %v", i, got[i], want[i])
		}
	}
	if bad > 0 {
		t.Fatalf("%d wrong frames", bad)
	}
	pr, err := media.Probe(ctx, out)
	if err != nil || math.Abs(pr.Duration-4.5) > 0.02 || !pr.HasAudio {
		t.Fatalf("%+v %v", pr, err)
	}
	// second export reuses everything; a change to one clip redoes only its piece
	if _, st2 := e.export("standard"); st2.Reused != st.Pieces || st.Pieces < 2 {
		t.Fatalf("%+v %+v", st, st2)
	}
	e.do(project.Op{Op: "clip.set", ID: id, Set: map[string]any{"color.brightness": 1.5}})
	if _, st3 := e.export("standard"); st3.Reused != st.Pieces-1 {
		t.Fatalf("%+v", st3)
	}
}

func TestTransitions(t *testing.T) {
	F := project.F
	// A is 50 grey, B 200 grey (as full-range RGB); check the middle of a 1s transition at two spots
	for _, c := range []struct {
		kind        string
		left, right func(a, b float64) float64
	}{
		{"crossfade", func(a, b float64) float64 { return (a + b) / 2 }, func(a, b float64) float64 { return (a + b) / 2 }},
		{"dip-black", func(a, b float64) float64 { return 16 }, func(a, b float64) float64 { return 16 }},
		{"wipe-right", func(a, b float64) float64 { return b }, func(a, b float64) float64 { return a }},
		{"wipe-left", func(a, b float64) float64 { return a }, func(a, b float64) float64 { return b }},
		{"slide-left", func(a, b float64) float64 { return a }, func(a, b float64) float64 { return b }},
		{"slide-right", func(a, b float64) float64 { return b }, func(a, b float64) float64 { return a }},
	} {
		t.Run(c.kind, func(t *testing.T) {
			e := setup(t)
			e.do(project.Op{Op: "color.add", At: F(0), Duration: F(3), Track: "V1", Set: map[string]any{"fill": "#323232"}})
			id := e.do(project.Op{Op: "color.add", At: F(3), Duration: F(3), Track: "V1", Set: map[string]any{"fill": "#c8c8c8"}})[0][0]
			e.do(project.Op{Op: "transition.set", ID: id, Kind: c.kind, Duration: F(1)})
			out, _ := e.export("standard")
			l, r := lumas(t, out, 0.04), lumas(t, out, 0.96)
			if len(l) != 180 {
				t.Fatal(len(l))
			}
			a, b := l[60], l[150]
			if math.Abs(a-59) > 2 || math.Abs(b-188) > 2 {
				t.Fatalf("levels %v %v", a, b)
			}
			if math.Abs(l[105]-c.left(a, b)) > 6 || math.Abs(r[105]-c.right(a, b)) > 6 {
				t.Fatalf("middle: %v %v (a=%v b=%v)", l[105], r[105], a, b)
			}
			if math.Abs(l[89]-a) > 2 || math.Abs(l[121]-b) > 2 || math.Abs(r[121]-b) > 2 {
				t.Fatalf("edges: %v %v %v", l[89], l[121], r[121])
			}
		})
	}
}

// Everything at once, just to prove the graphs are valid ffmpeg.
func TestKitchenSink(t *testing.T) {
	e := setup(t)
	F := project.F
	m := e.imp(e.counter("it's a [test], ok.mp4", 25))
	png := filepath.Join(e.dir, "logo.png")
	ff(t, "-f", "lavfi", "-i", "color=red@0.5:s=101x77,format=rgba", "-frames:v", "1", png)
	im := e.imp(png)
	for i, tr := range project.Transitions {
		id := e.do(project.Op{Op: "clip.add", Media: m, In: F(0), Out: F(1)})[0][0]
		set := map[string]any{"motion": project.Motions[i%5], "fit": project.Fits[i%3], "rotation": float64(i * 7), "opacity": 0.8, "color.saturation": 2.5, "color.sepia": 0.3, "color.temperature": 0.5, "color.blur": 3.0, "fadeOut": 0.2, "normalize": i == 2, "denoise": i == 3, "flipH": true, "x": 0.1}
		if i%2 == 0 {
			set = map[string]any{"scale": 0.5 + float64(i)/8}
		}
		e.do(project.Op{Op: "clip.set", ID: id, Set: set}, project.Op{Op: "transition.set", ID: id, Kind: tr, Duration: F(0.4)})
	}
	e.do(project.Op{Op: "clip.add", Media: im, Track: "V2", At: F(1), Set: map[string]any{"scale": 0.3, "x": 0.3, "y": -0.3, "motion": "zoom-in", "transition.type": "wipe-left", "transition.duration": 0.5}})
	e.do(project.Op{Op: "text.add", At: F(0.5), Duration: F(3), Text: "It's 100% \\ : done, [ok]; 'q'\nनमस्ते दुनिया", Set: map[string]any{"text.font": "mukta", "text.box": true, "text.outline": 4.0, "transition.type": "slide-up", "transition.duration": 0.4}})
	for _, pr := range Presets {
		if pr.ID == "best" {
			continue
		}
		out, st := e.export(pr.ID)
		if s, err := os.Stat(out); err != nil || s.Size() < 500 {
			t.Fatal(pr.ID, err, st)
		}
		if pr.Ext == "mp4" {
			p, _ := e.s.Get()
			if n := len(lumas(t, out, 0.5)); n != int(math.Round(p.Duration()*30)) {
				t.Fatalf("%s: %d frames for %.2fs", pr.ID, n, p.Duration())
			}
		}
	}
	p, _ := e.s.Get()
	if err := Sheet(ctx, p, []float64{0, 1.2, 2.5, 4.1, 99}, "/tmp/sheet.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := Frame(ctx, p, 1.6, 0, "/tmp/frame.png"); err != nil {
		t.Fatal(err)
	}
}

// A 60% black box over mid grey must darken it by exactly 60%.
func TestTitleBoxOpacity(t *testing.T) {
	e := setup(t)
	F := project.F
	e.do(project.Op{Op: "color.add", At: F(0), Duration: F(1), Track: "V1", Set: map[string]any{"fill": "#c8c8c8"}})
	e.do(project.Op{Op: "text.add", At: F(0), Duration: F(1), Text: "a\\Nb {x}", Set: map[string]any{"text.box": true, "text.size": 200.0, "text.shadow": false}})
	p, _ := e.s.Get()
	out := filepath.Join(e.dir, "f.png")
	if err := Frame(ctx, p, 0, 0, out); err != nil {
		t.Fatal(err)
	}
	b := ff(t, "-i", out, "-vf", "format=rgb24", "-f", "rawvideo", "-")
	n := 0
	for i := 0; i < len(b); i += 3 {
		if math.Abs(float64(b[i])-80) <= 3 {
			n++
		}
	}
	if n < 2000 {
		t.Fatalf("only %d box pixels at the right level", n)
	}
	_ = os.Rename(out, "/tmp/frame2.png")
}

// Pictures must keep their colours, as PNG or JPEG, solid or see-through.
func TestImageColour(t *testing.T) {
	F := project.F
	for _, ext := range []string{"png", "jpg"} {
		for _, op := range []float64{1, 0.5} {
			e := setup(t)
			f := filepath.Join(e.dir, "p."+ext)
			ff(t, "-f", "lavfi", "-i", "color=0xd6336c:s=320x180,format=rgb24", "-frames:v", "1", "-q:v", "1", f)
			e.do(project.Op{Op: "clip.add", Media: e.imp(f), At: F(0), Duration: F(1), Set: map[string]any{"opacity": op}})
			p, _ := e.s.Get()
			out := filepath.Join(e.dir, "f.png")
			if err := Frame(ctx, p, 0, 0, out); err != nil {
				t.Fatal(err)
			}
			b := ff(t, "-i", out, "-vf", "format=rgb24,crop=1:1:100:90", "-f", "rawvideo", "-")
			for i, w := range []float64{214, 51, 108} {
				if math.Abs(float64(b[i])-w*op) > 5 {
					t.Fatalf("%s at %v: got %v", ext, op, b[:3])
				}
			}
		}
	}
}
