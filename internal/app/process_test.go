package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"offcut/internal/media"
	"offcut/internal/project"
)

// A short clip from a long recording should not cost the whole recording, and
// must show the same moments afterwards, with its sound.
func TestProcessOnlyWhatIsUsed(t *testing.T) {
	for _, kind := range []string{"denoise-video", "smooth-slow"} {
		t.Run(kind, func(t *testing.T) {
			s, d, mk := start(t)
			f := filepath.Join(d, "long.mp4")
			long := mk("long.mp4", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=24000/1001:d=12", "-f", "lavfi", "-i", "sine=d=12", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "12", "-pix_fmt", "yuv420p")
			r, err := s.Store.Apply(you, "", []project.Op{{Op: "clip.add", Media: long, In: project.F(5), Out: project.F(7), At: project.F(0), Set: map[string]any{"speed": 0.75}}})
			if err != nil {
				t.Fatal(err)
			}
			id := r.Created[0][0]
			if err := s.Process(ctx, you, id, kind, func(float64) {}); err != nil {
				t.Fatal(err)
			}
			p, _ := s.Store.Get()
			_, c := p.FindClip(id)
			m := p.FindMedia(c.MediaID)
			if m.Duration > 4.2 || c.In < 0.4 || c.In > 1.05 {
				t.Fatalf("made %.2fs and starts at %.3f, want at most 4 and 1", m.Duration, c.In)
			}
			_, snd := p.FindClip(r.Created[0][1])
			if snd.MediaID != c.MediaID || snd.In != c.In {
				t.Error("the sound should come from the same file and moment")
			}
			if kind == "smooth-slow" && math.Abs(m.FPS-40) > 0.05 {
				t.Errorf("made %.3f frames a second", m.FPS)
			}
			shot := func(path string, at float64) []byte {
				b, err := exec.Command("ffmpeg", "-v", "error", "-ss", fmt.Sprintf("%.5f", at), "-i", path, "-frames:v", "1", "-vf", "scale=160:90", "-f", "rawvideo", "-pix_fmt", "gray", "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			for k := 1; k < 48; k += 5 { // a hair early so seeking lands on the frame
				at := (math.Ceil(5*24000.0/1001) + float64(k)) * 1001 / 24000
				a, b := shot(f, at-0.004), shot(m.Path, at-5+c.In-0.012)
				if len(a) != len(b) || len(a) == 0 {
					t.Fatal("no picture")
				}
				diff := 0.0
				for i := range a {
					diff += math.Abs(float64(a[i]) - float64(b[i]))
				}
				if diff /= float64(len(a)); diff > 6 {
					t.Errorf("at %.3f the picture differs by %.1f", at, diff)
				}
			}
		})
	}
}

// A download that stopped part way still claims its full length, so it is caught on import.
func TestIncompleteFileIsRefused(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "a.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=3", "-pix_fmt", "yuv420p", "-movflags", "+faststart", f).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	if _, err := media.Probe(context.Background(), f); err != nil {
		t.Fatal("a whole file is fine:", err)
	}
	b, _ := os.ReadFile(f)
	cut := filepath.Join(d, "cut.mp4")
	if err := os.WriteFile(cut, b[:len(b)*7/10], 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := media.Probe(context.Background(), cut); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatal(err)
	}
}
