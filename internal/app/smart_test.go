package app

import (
	"context"
	"math"
	"os/exec"
	"path/filepath"
	"testing"

	"offcut/internal/media"
	"offcut/internal/project"
)

func start(t *testing.T) (*Session, string, func(name string, args ...string) string) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	d := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	st, err := project.Create(filepath.Join(d, "p"), "p", 640, 360, 30)
	if err != nil {
		t.Fatal(err)
	}
	s := Start(st, nil, false)
	t.Cleanup(func() { s.Close() })
	return s, d, func(name string, args ...string) string {
		f := filepath.Join(d, name)
		if _, err := media.Run(context.Background(), "ffmpeg", append(append([]string{"-v", "error", "-y"}, args...), f)...); err != nil {
			t.Fatal(err)
		}
		ids, _, err := s.Import(context.Background(), project.Actor{Name: "you"}, []string{f})
		if err != nil {
			t.Fatal(err)
		}
		return ids[0]
	}
}

var ctx, you = context.Background(), project.Actor{Name: "you"}

func (s *Session) must(t *testing.T, ops ...project.Op) string {
	t.Helper()
	r, err := s.Store.Apply(you, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Created[0]) == 0 {
		return ""
	}
	return r.Created[0][0]
}

func TestBeats(t *testing.T) {
	s, _, mk := start(t)
	for _, bpm := range []float64{92, 128} {
		// kick on each beat from 0.4s, over a held chord and off-beat ticks
		per := 60 / bpm
		id := mk("beat.wav", "-f", "lavfi", "-i", expr(per), "-t", "24")
		pr, _ := s.Store.Get()
		b, err := media.FindBeats(ctx, pr.FindMedia(id))
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(b.BPM-bpm) > 0.6 {
			t.Errorf("tempo %v, want %v", b.BPM, bpm)
		}
		for _, x := range b.Times {
			ph := math.Mod(x-0.4+per*10, per)
			if ph = math.Min(ph, per-ph); ph > 0.05 {
				t.Errorf("%v bpm: beat at %v is %.3fs off", bpm, x, ph)
				break
			}
		}
		s.must(t, project.Op{Op: "media.remove", ID: id})
	}
}

func expr(per float64) string {
	f := func(v float64) string { return trim(v) }
	return "aevalsrc='0.7*sin(2*PI*60*t)*exp(-14*mod(t-0.4+" + f(per*10) + "," + f(per) + "))+0.08*sin(2*PI*330*t)+0.1*(random(0)-0.5)*exp(-60*mod(t-0.4+" + f(per*10.5) + "," + f(per) + "))':s=44100"
}

func trim(v float64) string {
	b := []byte{}
	n := int64(math.Round(v * 1e6))
	for _, d := range []int64{1e7, 1e6} {
		b = append(b, byte('0'+n/d%10))
	}
	b = append(b, '.')
	for _, d := range []int64{1e5, 1e4, 1e3, 1e2, 10, 1} {
		b = append(b, byte('0'+n/d%10))
	}
	return string(b)
}

func TestDuckMatchProcess(t *testing.T) {
	s, _, mk := start(t)
	F := project.F
	talk := mk("talk.mp4", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=10", "-f", "lavfi", "-i", "aevalsrc='0.4*sin(2*PI*200*t)*(between(t,2,4)+between(t,7,9))':s=48000:d=10", "-shortest", "-c:v", "libx264", "-preset", "ultrafast")
	music := mk("music.wav", "-f", "lavfi", "-i", "sine=440:d=12")
	c := s.must(t, project.Op{Op: "clip.add", Media: talk})
	m := s.must(t, project.Op{Op: "clip.add", Media: music, Out: F(10)})
	n, err := s.Duck(ctx, you, m, 0.25)
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	p, _ := s.Store.Get()
	_, k := p.FindClip(m)
	for at, want := range map[float64]float64{1: 1, 3: 0.25, 5.5: 1, 8: 0.25, 9.9: 1} {
		if v := k.At("volume", at); math.Abs(v-want) > 0.02 {
			t.Errorf("music at %v is %v, want %v", at, v, want)
		}
	}

	dark := mk("dark.mp4", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=2", "-vf", "colorlevels=romax=0.5:gomax=0.5:bomax=0.6", "-c:v", "libx264", "-preset", "ultrafast")
	d := s.must(t, project.Op{Op: "clip.add", Media: dark})
	if err := s.MatchLook(ctx, you, d, c); err != nil {
		t.Fatal(err)
	}
	p, _ = s.Store.Get()
	if _, k := p.FindClip(d); k.Color.Contrast < 1.2 && k.Color.Brightness < 1.2 {
		t.Errorf("a dark shot should be lifted: %+v", k.Color)
	}

	for _, kind := range []string{"stabilize", "denoise-video", "smooth-slow"} {
		was := p.FindMedia(dark).ID
		if err := s.Process(ctx, you, d, kind, func(float64) {}); err != nil {
			t.Fatal(kind, err)
		}
		q, _ := s.Store.Get()
		if _, k := q.FindClip(d); k.MediaID == was {
			t.Error(kind, "did not swap the source")
		}
		if _, err := s.Store.Undo("you"); err != nil {
			t.Fatal(err)
		}
		q, _ = s.Store.Get()
		if _, k := q.FindClip(d); k.MediaID != was {
			t.Error(kind, "undo should bring the original back")
		}
	}
}
