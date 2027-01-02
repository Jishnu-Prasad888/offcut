package render

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"offcut/internal/media"
	"offcut/internal/project"
)

// A clip that gets evenly brighter shows which moment is on screen. With a speed
// curve, every frame must show the moment the curve says, and the sound keep its length.
func TestRampRenders(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=160x90:r=60:d=4,format=gray,geq=lum='16+T*50'", "-f", "lavfi", "-i", "sine=440:d=4", "-pix_fmt", "yuv420p", "-crf", "5", "-shortest", f).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	m, err := media.Probe(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	e := setup(t)
	s := e.s
	at := 0.0
	if _, err := s.Apply(project.Actor{}, "", []project.Op{{Op: "media.add", NewMedia: m}, {Op: "clip.add", Media: "m1", At: &at}}); err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get()
	var c *project.Clip
	for _, tr := range p.Tracks {
		for _, k := range tr.Clips {
			if tr.Kind == "video" {
				c = k
			}
		}
	}
	if _, err := s.Apply(project.Actor{}, "", []project.Op{{Op: "clip.ramp", ID: c.ID, Kind: "hit"}}); err != nil {
		t.Fatal(err)
	}
	p, _ = s.Get()
	_, c = p.FindClip(c.ID)
	out := filepath.Join(dir, "o.mp4")
	if _, err := Export(context.Background(), p, Job{Out: out, Preset: "standard", CacheIn: s.Dir}, nil); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("ffmpeg", "-v", "error", "-i", out, "-vf", "scale=1:1:flags=area,format=gray", "-f", "rawvideo", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 120 {
		t.Error("frames:", len(b))
	}
	b0, _ := exec.Command("ffmpeg", "-v", "error", "-i", f, "-vf", "scale=1:1:flags=area,format=gray", "-f", "rawvideo", "-").Output()
	for i := 2; i < len(b)-2; i++ {
		src := c.Source(float64(i) / 30)
		want := (float64(b0[min(len(b0)-1, int(src*60))]) - 16) * 255 / 219 // the export is tagged with its range, the made-up source is not
		if d := math.Abs(float64(b[i]) - want); d > 5 {
			t.Errorf("frame %d shows %d, want %.0f", i, b[i], want)
		}
	}
	d, _ := exec.Command("ffprobe", "-v", "error", "-select_streams", "a", "-show_entries", "stream=duration", "-of", "csv=p=0", out).Output()
	var sec float64
	fmt.Sscan(strings.TrimSpace(string(d)), &sec)
	if math.Abs(sec-4) > 0.1 {
		t.Error("sound lasts", sec)
	}
}
