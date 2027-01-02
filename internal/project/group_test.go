package project

import (
	"math"
	"math/rand"
	"sync"
	"testing"
)

// pair adds footage and returns its picture and its sound.
func pair(t *testing.T, s *Store, o Op) (v, a string) {
	t.Helper()
	o.Op, o.Media = "clip.add", "m1"
	c := must(t, s, "you", o).Created[0]
	if len(c) != 2 {
		t.Fatal("want a picture and a sound", c)
	}
	return c[0], c[1]
}

func at(t *testing.T, s *Store, id, track string, start, dur float64) *Clip {
	t.Helper()
	p, _ := s.Get()
	tr, c := p.FindClip(id)
	if c == nil {
		t.Fatal("no clip", id)
	}
	if tr.ID != track || math.Abs(c.Start-start) > 1e-6 || math.Abs(c.Duration-dur) > 1e-6 {
		t.Fatalf("%s is on %s from %v for %v, want %s from %v for %v", id, tr.ID, c.Start, c.Duration, track, start, dur)
	}
	return c
}

func TestSoundIsItsOwnClip(t *testing.T) {
	s := setup(t)
	v, a := pair(t, s, Op{Out: F(5), Set: map[string]any{"volume": 0.5}})
	if c := at(t, s, v, "V1", 0, 5); !c.Muted || c.Group == "" {
		t.Fatalf("%+v", c)
	}
	if c := at(t, s, a, "A1", 0, 5); c.Muted || c.Volume != 0.5 {
		t.Fatalf("%+v", c)
	}
	// each has its own settings, and sound settings given to the picture reach the sound
	must(t, s, "you", Op{Op: "clip.set", ID: a, Set: map[string]any{"fadeOut": 1.0}})
	must(t, s, "you", Op{Op: "clip.set", ID: v, Set: map[string]any{"volume": 0.2, "scale": 2.0}})
	must(t, s, "you", Op{Op: "key.put", ID: v, Kind: "volume", At: F(1), Value: F(0.1)})
	if c := at(t, s, v, "V1", 0, 5); c.FadeOut != 0 || c.Volume != 1 || c.Scale != 2 || len(c.Keys) != 0 {
		t.Fatalf("%+v", c)
	}
	if c := at(t, s, a, "A1", 0, 5); c.FadeOut != 1 || c.Volume != 0.2 || c.Scale != 1 || len(c.Keys["volume"]) != 1 {
		t.Fatalf("%+v", c)
	}
	// only a picture when it is muted, only a sound on an audio track
	if n := must(t, s, "you", Op{Op: "clip.add", Media: "m1", Out: F(1), Set: map[string]any{"muted": true}}).Created[0]; len(n) != 1 {
		t.Fatal(n)
	}
	if n := must(t, s, "you", Op{Op: "clip.add", Media: "m1", Out: F(1), Track: "A1", At: F(8)}).Created[0]; len(n) != 1 {
		t.Fatal(n)
	}
}

func TestGroupEditsTogether(t *testing.T) {
	for _, grab := range []string{"picture", "sound"} {
		s := setup(t)
		v1, a1 := pair(t, s, Op{Out: F(5)})
		v2, a2 := pair(t, s, Op{Out: F(5)})
		id := map[string]string{"picture": v1, "sound": a1}[grab]

		must(t, s, "you", Op{Op: "clip.trim", ID: id, From: F(1), Ripple: true, Mode: "clamp"})
		at(t, s, v1, "V1", 0, 4)
		if c := at(t, s, a1, "A1", 0, 4); c.In != 1 {
			t.Fatal(c.In)
		}
		at(t, s, v2, "V1", 4, 5)
		at(t, s, a2, "A1", 4, 5)

		must(t, s, "you", Op{Op: "clip.speed", ID: id, Value: F(2), Ripple: true})
		at(t, s, v1, "V1", 0, 2)
		at(t, s, a1, "A1", 0, 2)
		at(t, s, a2, "A1", 2, 5)

		must(t, s, "you", Op{Op: "clip.move", ID: id, At: F(6.9), Mode: "insert", Ripple: true})
		at(t, s, v2, "V1", 0, 5)
		at(t, s, a2, "A1", 0, 5)
		at(t, s, v1, "V1", 5, 2)
		at(t, s, a1, "A1", 5, 2)

		r := must(t, s, "you", Op{Op: "clip.split", ID: id, At: F(6)}).Created[0]
		if len(r) != 2 {
			t.Fatal(r)
		}
		must(t, s, "you", Op{Op: "clip.move", ID: r[0], At: F(9)}) // the halves are two pairs now
		at(t, s, r[1], "A1", 9, 1)
		at(t, s, v1, "V1", 5, 1)
		at(t, s, a1, "A1", 5, 1)

		d := must(t, s, "you", Op{Op: "clip.duplicate", ID: id}).Created[0]
		at(t, s, d[0], "V1", 6, 1)
		at(t, s, d[1], "A1", 6, 1)
		must(t, s, "you", Op{Op: "clip.delete", ID: id, Ripple: true})
		at(t, s, d[0], "V1", 5, 1)
		at(t, s, d[1], "A1", 5, 1)

		must(t, s, "you", Op{Op: "clip.ungroup", ID: d[1]})
		must(t, s, "you", Op{Op: "clip.move", ID: d[1], At: F(6.5)})
		at(t, s, d[0], "V1", 5, 1)
		at(t, s, d[1], "A1", 6.5, 1)
		must(t, s, "you", Op{Op: "clip.trim", ID: d[1], To: F(7)})
		at(t, s, d[0], "V1", 5, 1)
		must(t, s, "you", Op{Op: "clip.group", IDs: []string{d[0], d[1]}})
		must(t, s, "you", Op{Op: "clip.move", ID: d[0], Delta: F(0.5)})
		at(t, s, d[1], "A1", 7, 0.5)
	}
}

// Music is not in the way, and does not move when footage does.
func TestMusicStaysPut(t *testing.T) {
	s := setup(t)
	must(t, s, "you", Op{Op: "media.add", NewMedia: &Media{Name: "song.mp3", Path: "/song.mp3", Kind: "audio", Duration: 60, HasAudio: true}})
	v1, a1 := pair(t, s, Op{Out: F(5)})
	song := must(t, s, "you", Op{Op: "clip.add", Media: "m2"}).Created[0][0]
	p, _ := s.Get()
	tr, _ := p.FindClip(song)
	at(t, s, song, tr.ID, 0, 60) // under the footage, not after it
	v2, a2 := pair(t, s, Op{Out: F(3), At: F(0), Mode: "insert"})
	at(t, s, v2, "V1", 0, 3)
	at(t, s, a2, "A1", 0, 3)
	at(t, s, v1, "V1", 3, 5)
	at(t, s, a1, "A1", 3, 5)
	must(t, s, "you", Op{Op: "clip.delete", ID: v2, Ripple: true})
	at(t, s, v1, "V1", 0, 5)
	at(t, s, a1, "A1", 0, 5)
	at(t, s, song, tr.ID, 0, 60)
	// replacing a picture replaces its sound
	v3, a3 := pair(t, s, Op{Out: F(2), At: F(1), Mode: "overwrite"})
	at(t, s, v3, "V1", 1, 2)
	at(t, s, a3, "A1", 1, 2)
	at(t, s, a1, "A1", 0, 1)
	// a locked track is left alone
	must(t, s, "you", Op{Op: "track.set", ID: "A1", Set: map[string]any{"locked": true}})
	must(t, s, "you", Op{Op: "clip.move", ID: v3, At: F(20)})
	at(t, s, a3, "A1", 1, 2)
}

// Whatever is done, picture and sound of one file must stay in step.
func TestFuzzInStep(t *testing.T) {
	did, mu := map[string]int{}, sync.Mutex{}
	var wg sync.WaitGroup
	defer func() {
		for _, o := range []string{"clip.add", "clip.move", "clip.trim", "clip.split", "clip.delete", "range.delete", "clip.speed", "clip.duplicate", "gaps.close", "clip.set", "clip.freeze"} {
			if did[o] < 20 {
				t.Errorf("%s was hardly tried: %d", o, did[o])
			}
		}
	}()
	defer wg.Wait()
	for part := int64(0); part < 6; part++ {
		wg.Go(func() {
			for seed := part; seed < 400; seed += 6 {
				inStepRun(t, seed, func(op string) { mu.Lock(); did[op]++; mu.Unlock() })
			}
		})
	}
}

func inStepRun(t *testing.T, seed int64, did func(string)) {
	r := rand.New(rand.NewSource(seed))
	s := setup(t)
	must(t, s, "you", Op{Op: "media.add", NewMedia: &Media{Name: "p.png", Path: "/p.png", Kind: "image", Width: 10, Height: 10}})
	for i := 0; i < 50; i++ {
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
		mode := []string{"", "insert", "overwrite", "free", "clamp"}[r.Intn(5)]
		tr := []string{"V1", "V2", "A1", "A2", "", ""}[r.Intn(6)]
		rip := r.Intn(2) == 0
		from, to := tm(), tm()
		ops := []Op{
			{Op: "clip.add", Media: "m1", In: tm(), Duration: F(1 + r.Float64()*3), At: tm(), Mode: mode},
			{Op: "clip.add", Media: "m2", At: tm(), Mode: mode}, {Op: "clip.move", ID: pick(), At: tm(), Track: tr, Mode: mode, Ripple: rip},
			{Op: "clip.move", IDs: []string{pick(), pick()}, Delta: F(r.Float64()*6 - 3), Mode: mode, Ripple: rip},
			{Op: "clip.trim", ID: pick(), From: from, Ripple: rip, Mode: mode}, {Op: "clip.trim", ID: pick(), To: to, Ripple: rip, Mode: mode},
			{Op: "clip.split", All: true, At: tm()}, {Op: "clip.split", ID: pick(), At: tm()}, {Op: "clip.delete", IDs: []string{pick(), pick()}, Ripple: rip},
			{Op: "range.delete", From: from, To: to}, {Op: "clip.speed", IDs: []string{pick(), pick()}, Value: F(0.3 + r.Float64()*3), Ripple: rip},
			{Op: "clip.duplicate", IDs: []string{pick(), pick()}}, {Op: "gaps.close"}, {Op: "clip.set", ID: pick(), Set: map[string]any{"reverse": rip}},
			{Op: "clip.freeze", ID: pick(), At: tm(), Duration: F(1)},
		}
		op := ops[r.Intn(len(ops))]
		if _, err := s.Apply(Actor{"you", ""}, "", []Op{op}); err == nil {
			did(op.Op)
		}
		p, _ = s.Get()
		for _, tk := range p.Tracks {
			for _, c := range tk.Clips {
				if c.Group == "" {
					if c.Kind == "media" && c.MediaID == "m1" && !c.Freeze {
						t.Errorf("seed %d step %d: %+v left %s without its partner", seed, i, op, c.ID)
						return
					}
					continue
				}
				ms := p.members(c.Group)
				if len(ms) != 2 || ms[0].t.Kind != "video" || ms[1].t.Kind != "audio" || !inStep(ms[0].c, ms[1].c) {
					t.Errorf("seed %d step %d: %+v put %s out of step: %+v %+v", seed, i, op, c.Group, ms[0].c, ms[len(ms)-1].c)
					return
				}
			}
		}
	}
	s.Close()
}
