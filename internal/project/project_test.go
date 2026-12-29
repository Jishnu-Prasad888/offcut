package project

import (
	"encoding/json"
	"math/rand"
	"testing"
)

func setup(t *testing.T) *Store {
	s, err := Create(t.TempDir()+"/p", "p", 1920, 1080, 30)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s, "you", Op{Op: "media.add", NewMedia: &Media{Name: "a.mp4", Path: "/a.mp4", Kind: "video", Duration: 20, HasAudio: true, Width: 1920, Height: 1080}})
	return s
}

func must(t *testing.T, s *Store, who string, ops ...Op) Result {
	t.Helper()
	task := ""
	if who == "claude" {
		task = "t1"
	}
	r, err := s.Apply(Actor{who, task}, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSplitRippleInsert(t *testing.T) {
	s := setup(t)
	a := must(t, s, "you", Op{Op: "clip.add", Media: "m1", In: F(0), Out: F(10)}).Created[0][0]
	b := must(t, s, "you", Op{Op: "clip.split", ID: a, At: F(4)}).Created[0][0]
	must(t, s, "you", Op{Op: "clip.delete", ID: a, Ripple: true})
	p, _ := s.Get()
	_, c := p.FindClip(b)
	if c.Start != 0 || c.Duration != 6 || c.In != 4 {
		t.Fatalf("%+v", c)
	}
	if _, err := s.Apply(Actor{"you", ""}, "", []Op{{Op: "clip.add", Media: "m1", At: F(1), Out: F(2)}}); err == nil {
		t.Fatal("overlap should be refused")
	}
	must(t, s, "you", Op{Op: "clip.add", Media: "m1", At: F(1), Out: F(2), Mode: "insert"})
	p, _ = s.Get()
	if _, c = p.FindClip(b); c.Start != 2 {
		t.Fatalf("insert should push: %v", c.Start)
	}
	must(t, s, "you", Op{Op: "range.delete", From: F(1), To: F(3)})
	p, _ = s.Get()
	if p.Duration() != 6 {
		t.Fatal(p.Duration())
	}
}

func TestReorderByDrag(t *testing.T) {
	s := setup(t)
	var ids []string
	for i := 0; i < 3; i++ {
		ids = append(ids, must(t, s, "you", Op{Op: "clip.add", Media: "m1", Out: F(2)}).Created[0][0])
	}
	must(t, s, "you", Op{Op: "clip.move", ID: ids[2], At: F(0.2), Mode: "insert", Ripple: true})
	must(t, s, "you", Op{Op: "clip.move", ID: ids[2], At: F(6), Mode: "insert", Ripple: true})
	p, _ := s.Get()
	for i, c := range p.FindTrack("V1").Clips {
		if c.ID != ids[i] || c.Start != float64(i*2) {
			t.Fatalf("%d %s %v", i, c.ID, c.Start)
		}
	}
}

// Undoing the agent must keep what the user did to the same clip meanwhile.
func TestUndoAgentKeepsUserEdit(t *testing.T) {
	s := setup(t)
	a := must(t, s, "you", Op{Op: "clip.add", Media: "m1", Out: F(5)}).Created[0][0]
	must(t, s, "claude", Op{Op: "clip.set", ID: a, Set: map[string]any{"volume": 0.2, "scale": 2.0}})
	must(t, s, "claude", Op{Op: "text.add", Text: "Hi", At: F(1)})
	must(t, s, "you", Op{Op: "clip.move", ID: a, At: F(3)})
	must(t, s, "you", Op{Op: "clip.set", ID: a, Set: map[string]any{"scale": 1.5}})
	r, err := s.UndoTask("t1", false)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get()
	_, c := p.FindClip(a)
	if c.Volume != 1 || c.Scale != 1.5 || c.Start != 3 || r.Kept != 1 || len(p.FindTrack("V2").Clips) != 0 {
		t.Fatalf("%+v %+v", c, r)
	}
	if _, err := s.UndoTask("t1", true); err != nil {
		t.Fatal(err)
	}
	if p, _ = s.Get(); len(p.FindTrack("V2").Clips) != 1 {
		t.Fatal("redo")
	}
}

func TestBadValuesAndAtomicBatch(t *testing.T) {
	s := setup(t)
	a := must(t, s, "you", Op{Op: "clip.add", Media: "m1", Out: F(5)}).Created[0][0]
	for _, set := range []map[string]any{{"volume": 9.0}, {"nope": 1.0}, {"fit": "x"}, {"start": 1.0}, {"color.zap": 1.0}, {"color": 1.0}, {"volume": "loud"}, {"text.size": 3.0}} {
		if _, err := s.Apply(Actor{"you", ""}, "", []Op{{Op: "clip.delete", ID: a}, {Op: "clip.set", ID: a, Set: set}}); err == nil {
			t.Fatal(set)
		}
		if _, err := s.Apply(Actor{"you", ""}, "", []Op{{Op: "clip.set", ID: a, Set: set}}); err == nil {
			t.Fatal(set)
		}
	}
	p, _ := s.Get()
	if _, c := p.FindClip(a); c == nil {
		t.Fatal("failed batch must change nothing")
	}
}

// Random edits from two people, then undo everything: must land on the start.
func TestFuzzUndo(t *testing.T) {
	for seed := int64(0); seed < 150; seed++ {
		r := rand.New(rand.NewSource(seed))
		s := setup(t)
		start, _ := s.Get()
		n := 0
		for i := 0; i < 60; i++ {
			p, _ := s.Get()
			var ids []string
			for _, tr := range p.Tracks {
				for _, c := range tr.Clips {
					ids = append(ids, c.ID)
				}
			}
			pick := func() string {
				if len(ids) == 0 {
					return "x"
				}
				return ids[r.Intn(len(ids))]
			}
			tm := func() *float64 { return F(r.Float64() * 25) }
			mode := []string{"", "insert", "overwrite", "free"}[r.Intn(4)]
			tr := []string{"V1", "V2", "A1", ""}[r.Intn(4)]
			rip := r.Intn(2) == 0
			ops := []Op{
				{Op: "clip.add", Media: "m1", In: tm(), Duration: F(1 + r.Float64()*3), At: tm(), Track: tr, Mode: mode},
				{Op: "text.add", At: tm(), Track: tr, Mode: mode}, {Op: "clip.move", IDs: []string{pick(), pick()}, At: tm(), Track: tr, Mode: mode, Ripple: rip},
				{Op: "clip.trim", ID: pick(), From: tm(), To: tm(), Ripple: rip, Mode: mode}, {Op: "clip.split", All: true, At: tm()},
				{Op: "clip.delete", ID: pick(), Ripple: rip}, {Op: "range.delete", From: tm(), To: tm()}, {Op: "clip.speed", ID: pick(), Value: F(0.3 + r.Float64()*3), Ripple: rip},
				{Op: "clip.duplicate", ID: pick()}, {Op: "clip.detach", ID: pick()}, {Op: "gaps.close"}, {Op: "track.add"}, {Op: "marker.add", At: tm()},
				{Op: "clip.set", ID: pick(), Set: map[string]any{"scale": 1 + r.Float64()}},
				{Op: "clip.set", ID: pick(), Set: map[string]any{"reverse": rip}}, {Op: "clip.freeze", ID: pick(), At: tm(), Duration: F(1)},
				{Op: "key.put", ID: pick(), Kind: "x", At: tm(), Value: F(r.Float64())}, {Op: "effect.add", ID: pick(), Kind: "grain"}, {Op: "effect.remove", ID: pick(), All: true},
			}
			who := []string{"you", "claude"}[r.Intn(2)]
			h := len(s.hist)
			if _, err := s.Apply(Actor{who, ""}, "", []Op{ops[r.Intn(len(ops))]}); err == nil && len(s.hist) > h {
				n++
			}
		}
		end, _ := s.Get()
		for i := 0; i < n; i++ {
			if res, err := s.Undo(""); err != nil || res.Kept != 0 {
				t.Fatalf("seed %d undo %d/%d: %v %+v", seed, i, n, err, res)
			}
		}
		same := func(a, b *Project, what string) {
			a.NextID, b.NextID = 0, 0
			x, _ := json.Marshal(entitiesNoOrder(a))
			y, _ := json.Marshal(entitiesNoOrder(b))
			if string(x) != string(y) {
				t.Fatalf("seed %d %s:\n%s\n%s", seed, what, x, y)
			}
		}
		back, _ := s.Get()
		same(start, back, "undo all")
		for i := 0; i < n; i++ {
			if _, err := s.Redo(""); err != nil {
				t.Fatalf("seed %d redo: %v", seed, err)
			}
		}
		again, _ := s.Get()
		same(end, again, "redo all")
		s.Close()
	}
}

func entitiesNoOrder(p *Project) map[string]any {
	m := map[string]any{}
	for k, v := range entities(p) {
		delete(v, "_i")
		m[k[0]+k[1]] = v
	}
	return m
}

// Cutting a clip must not change what is seen at any moment.
func TestSplitKeepsMotionAndSource(t *testing.T) {
	for _, rev := range []bool{false, true} {
		s := setup(t)
		a := must(t, s, "you", Op{Op: "clip.add", Media: "m1", In: F(2), Out: F(12)}).Created[0][0]
		must(t, s, "you", Op{Op: "clip.set", ID: a, Set: map[string]any{"reverse": rev}}, Op{Op: "clip.speed", ID: a, Value: F(2)},
			Op{Op: "keys.set", ID: a, Kind: "x", Keys: []Key{{T: 0, V: 0}, {T: 3, V: 1, Ease: "overshoot"}, {T: 5, V: -1}}})
		see := func(at float64) (float64, float64) {
			p, _ := s.Get()
			for _, c := range p.FindTrack("V1").Clips {
				if lt := at - c.Start; lt >= 0 && at < c.End() {
					src := c.In + lt*c.Speed
					if c.Reverse {
						src = c.In + (c.Duration-lt)*c.Speed
					}
					return c.At("x", lt), src
				}
			}
			t.Fatal(at)
			return 0, 0
		}
		var want [][2]float64
		for i := 0; i < 50; i++ {
			x, y := see(float64(i) / 10)
			want = append(want, [2]float64{x, y})
		}
		b := must(t, s, "you", Op{Op: "clip.split", ID: a, At: F(2)}).Created[0][0]
		must(t, s, "you", Op{Op: "clip.split", ID: b, At: F(3.5)})
		must(t, s, "you", Op{Op: "clip.trim", ID: b, From: F(2.5)}, Op{Op: "clip.trim", ID: b, From: F(2)}, Op{Op: "clip.trim", ID: b, To: F(3)}, Op{Op: "clip.trim", ID: b, To: F(3.5)})
		for i, w := range want {
			if x, y := see(float64(i) / 10); x-w[0] > 1e-6 || w[0]-x > 1e-6 || y-w[1] > 1e-6 || w[1]-y > 1e-6 {
				t.Fatalf("reverse=%v at %v: %v %v want %v", rev, float64(i)/10, x, y, w)
			}
		}
	}
}
