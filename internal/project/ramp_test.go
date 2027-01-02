package project

import (
	"math"
	"testing"
)

func TestRampKeepsItsEnds(t *testing.T) {
	for n, r := range Ramps {
		c := &Clip{Kind: "media", In: 3, Duration: 2, Speed: 1.5, Ramp: r}
		if a, b := c.Source(0), c.Source(2); math.Abs(a-3) > 1e-9 || math.Abs(b-6) > 1e-9 {
			t.Error(n, a, b)
		}
		for x := 0.0; x < 2.3; x += 0.01 { // always forwards, and the rate is the slope
			got := (c.Source(x+1e-5) - c.Source(x)) / 1e-5
			if got <= 0 || x < 1.99 && math.Abs(got-c.RateAt(x)) > 0.02 {
				t.Fatal(n, x, got, c.RateAt(x))
			}
		}
	}
}

func TestSplitRamp(t *testing.T) {
	s, err := Create(t.TempDir(), "r", 320, 180, 30)
	if err != nil {
		t.Fatal(err)
	}
	do := func(o Op) Result {
		t.Helper()
		r, err := s.Apply(Actor{}, "", []Op{o})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	do(Op{Op: "media.add", NewMedia: &Media{Name: "a", Path: "/a.mp4", Kind: "video", Duration: 10, FPS: 30, Width: 320, Height: 180}})
	at := 0.0
	id := do(Op{Op: "clip.add", Media: "m1", At: &at}).Created[0][0]
	do(Op{Op: "clip.ramp", ID: id, Kind: "hit"})
	p, _ := s.Get()
	_, whole := p.FindClip(id)
	old := whole.Clone()
	cut := 4.0
	do(Op{Op: "clip.split", ID: id, At: &cut})
	p, _ = s.Get()
	for _, tr := range p.Tracks {
		for _, c := range tr.Clips {
			for x := 0.0; x < c.Duration; x += 0.1 {
				if a, b := c.Source(x), old.Source(c.Start+x); math.Abs(a-b) > 0.06 {
					t.Fatalf("%s at %.1f plays %.3f, was %.3f", c.ID, x, a, b)
				}
			}
		}
	}
}

func TestShortNames(t *testing.T) {
	c := defaultClip("text")
	c.Text = defaultText()
	if err := patchClip(c, map[string]any{"contrast": 1.2, "size": 90.0, "color.saturation": 0.5}); err != nil {
		t.Fatal(err)
	}
	if c.Color.Contrast != 1.2 || c.Text.Size != 90 || c.Color.Saturation != 0.5 {
		t.Error(c.Color, c.Text.Size)
	}
	if patchClip(c, map[string]any{"wibble": 1.0}) == nil {
		t.Error("made-up names must be refused")
	}
}
