package render

import (
	"math"
	"path/filepath"
	"testing"

	"offcut/internal/project"
)

// A slow zoom must move evenly. Resizing to whole pixels makes it tremble by a
// pixel on every frame, which the eye sees at once.
func TestSlowMovesAreEven(t *testing.T) {
	e := setup(t)
	F := project.F
	f := filepath.Join(e.dir, "dot.mp4")
	ff(t, "-f", "lavfi", "-i", "color=black:s=1280x720:r=30:d=3", "-vf", "drawbox=x=1000:y=150:w=50:h=50:color=white:t=fill,gblur=3,format=yuv420p", "-c:v", "libx264", "-crf", "8", f)
	m := e.imp(f)
	p, _ := e.s.Get()
	W, H := float64(p.Width), float64(p.Height)
	cases := []struct {
		name string
		set  map[string]any
		keys []project.Op
		at   func(t float64) (z, x, y float64)
	}{
		{"zoom in", map[string]any{"motion": "zoom-in"}, nil, func(t float64) (float64, float64, float64) { return 1 + 0.15*t/3, 0, 0 }},
		{"small and drifting", map[string]any{"scale": 0.6}, []project.Op{{Op: "keys.set", Kind: "x", Keys: []project.Key{{T: 0, V: -0.05, Ease: "linear"}, {T: 3, V: 0.05}}}}, func(t float64) (float64, float64, float64) { return 0.6, -0.05 + 0.1*t/3, 0 }},
		{"large", nil, []project.Op{{Op: "keys.set", Kind: "scale", Keys: []project.Key{{T: 0, V: 1, Ease: "linear"}, {T: 3, V: 1.3}}}, {Op: "keys.set", Kind: "y", Keys: []project.Key{{T: 0, V: 0, Ease: "linear"}, {T: 3, V: 0.1}}}}, func(t float64) (float64, float64, float64) { return 1 + 0.1*t, 0, 0.1 * t / 3 }},
	}
	for i, c := range cases {
		start := float64(i) * 3
		id := e.do(project.Op{Op: "clip.add", Media: m, In: F(0), Out: F(3), At: &start, Set: c.set})[0][0]
		for _, o := range c.keys {
			o.ID = id
			e.do(o)
		}
	}
	out, _ := e.export("standard")
	b := ff(t, "-i", out, "-vf", "format=gray", "-f", "rawvideo", "-")
	n := p.Width * p.Height
	for i, c := range cases {
		worst, mean := 0.0, [2]float64{}
		var off [][2]float64
		for k := 1; k < 88; k++ {
			fr := b[(i*90+k)*n : (i*90+k+1)*n]
			s, sx, sy := 0.0, 0.0, 0.0
			for j, v := range fr {
				if v > 40 {
					w := float64(v)
					s, sx, sy = s+w, sx+w*float64(j%p.Width), sy+w*float64(j/p.Width)
				}
			}
			z, x, y := c.at(float64(k) / 30)
			wx, wy := W/2+x*W+(1025.0/1280-0.5)*W*z, H/2+y*H+(175.0/720-0.5)*H*z
			d := [2]float64{sx/s + 0.5 - wx, sy/s + 0.5 - wy}
			off = append(off, d)
			mean[0], mean[1] = mean[0]+d[0]/87, mean[1]+d[1]/87
		}
		for _, d := range off {
			worst = math.Max(worst, math.Max(math.Abs(d[0]-mean[0]), math.Abs(d[1]-mean[1])))
		}
		if worst > 0.25 || math.Abs(mean[0]) > 0.6 || math.Abs(mean[1]) > 0.6 {
			t.Errorf("%s: trembles by %.2f px and sits %.2f, %.2f px off", c.name, worst, mean[0], mean[1])
		}
	}
}

// Frames that do not change are drawn once and held; every change must still
// land on its own frame.
func TestHeldGraphicFrames(t *testing.T) {
	e := setup(t)
	F := project.F
	svg := `<svg viewBox="0 0 {{w}} {{h}}"><rect width="{{w}}" height="{{h}}" fill="#ffffff" opacity="0.1"><animate attributeName="opacity" values="0.1;0.5" begin="0.5s" dur="0.5s" fill="freeze"/><animate attributeName="opacity" values="0.5;0.9" begin="2s" dur="0.5s" fill="freeze"/></rect></svg>`
	e.fill("#000000", "V1", 0, 4, nil)
	e.do(project.Op{Op: "graphic.add", At: F(0), Duration: F(4), Track: "V2", Text: svg})
	out, _ := e.export("standard")
	l := lumas(t, out, 0.5)
	if len(l) != 120 {
		t.Fatalf("%d frames", len(l))
	}
	ramp := func(t, a float64) float64 { return math.Max(0, math.Min(1, (t-a)/0.5)) }
	for i, v := range l {
		s := float64(i) / 30
		want := 16 + 219*(0.1+0.4*ramp(s, 0.5)+0.4*ramp(s, 2))
		if full := 255 * (want - 16) / 219; math.Abs(v-want) > 3 && math.Abs(v-full) > 3 {
			t.Errorf("frame %d: %.0f, want %.0f", i, v, want)
		}
	}
}
