package project

import (
	"math"
	"testing"
)

func (s *Store) clipAt(t *testing.T, id string) *Clip {
	t.Helper()
	p, _ := s.Get()
	_, c := p.FindClip(id)
	if c == nil {
		t.Fatal("no clip", id)
	}
	return c
}

func TestAddWithSpeed(t *testing.T) {
	s := setup(t)
	id := must(t, s, "you", Op{Op: "clip.add", Media: "a", In: F(2), Out: F(8), Set: map[string]any{"speed": 2.0}}).Created[0][0]
	if c := s.clipAt(t, id); c.Speed != 2 || c.In != 2 || math.Abs(c.Duration-3) > 1e-6 {
		t.Fatalf("speed %v, in %v, %v long", c.Speed, c.In, c.Duration)
	}
}

func TestNamesInABatch(t *testing.T) {
	s := setup(t)
	r := must(t, s, "you", Op{Op: "clip.add", Media: "a.mp4", In: F(0), Out: F(4), As: "intro"}, Op{Op: "clip.set", ID: "$intro", Set: map[string]any{"opacity": 0.5}})
	if c := s.clipAt(t, r.Created[0][0]); c.Opacity != 0.5 {
		t.Fatal(c.Opacity)
	}
	if _, err := s.Apply(Actor{Name: "you"}, "", []Op{{Op: "clip.set", ID: "$nobody", Set: map[string]any{"opacity": 1.0}}}); err == nil {
		t.Fatal("an unknown name must be refused")
	}
}

func TestSlip(t *testing.T) {
	s := setup(t)
	id := must(t, s, "you", Op{Op: "clip.add", Media: "a", In: F(1), Out: F(5)}).Created[0][0]
	was := s.clipAt(t, id)
	must(t, s, "you", Op{Op: "clip.slip", ID: id, At: F(10)})
	if c := s.clipAt(t, id); c.In != 10 || c.Start != was.Start || c.Duration != was.Duration {
		t.Fatalf("%+v", c)
	}
	must(t, s, "you", Op{Op: "clip.slip", ID: id, Delta: F(-3)})
	if c := s.clipAt(t, id); math.Abs(c.In-7) > 1e-6 {
		t.Fatal(c.In)
	}
}
