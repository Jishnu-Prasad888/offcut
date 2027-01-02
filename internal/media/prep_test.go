package media

import (
	"context"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"offcut/internal/project"
)

// The clips show what is still being made, so every stage has to begin and end.
func TestPrepSaysWhatIsLeft(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	d := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	ctx := context.Background()
	var ms []*project.Media
	for _, id := range []string{"a", "b"} {
		f := filepath.Join(d, id+".mp4")
		if _, err := Run(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:d=2", "-f", "lavfi", "-i", "sine=d=2", f); err != nil {
			t.Fatal(err)
		}
		m, err := Probe(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		m.ID = id
		ms = append(ms, m)
	}
	var mu sync.Mutex
	saw := map[string][]Assets{}
	p := NewPrep(func(a Assets) { mu.Lock(); saw[a.Media] = append(saw[a.Media], a); mu.Unlock() })
	for _, m := range ms {
		p.Add(m)
	}
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		left := 0
		for _, a := range p.All() {
			if a.Drawing || a.Listening || a.Copying != "" {
				left++
			}
		}
		if left == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("never finished", p.All())
		}
	}
	p.Close()
	mu.Lock()
	defer mu.Unlock()
	for _, id := range []string{"a", "b"} {
		first, ran := saw[id][0], false
		if !first.Drawing || !first.Listening || first.Copying != "waiting" {
			t.Fatal("does not start with everything to do", first)
		}
		for _, a := range saw[id] {
			ran = ran || a.Copying == "running"
		}
		if last := saw[id][len(saw[id])-1]; !ran || !last.Proxy || !last.Peaks || last.Strip == nil || last.Error != "" {
			t.Fatal("bad end", ran, last)
		}
	}

	// opened again, with the only slow worker stuck: files made before are ready at once
	p = NewPrep(nil)
	defer p.Close()
	hold := make(chan struct{})
	defer close(hold)
	p.slow <- func() { <-hold }
	p.Add(ms[0])
	if a := p.All()[0]; !a.Proxy || !a.Peaks || a.Strip == nil || a.Copying != "" || a.Drawing || a.Listening {
		t.Fatal("waited for another file", a)
	}
	// a file that is not there has nothing to wait for
	p.Add(&project.Media{ID: "gone", Kind: "video", HasAudio: true, Path: filepath.Join(d, "gone.mp4")})
	for _, a := range p.All() {
		if a.Media == "gone" && (!a.Missing || a.Drawing || a.Listening || a.Copying != "") {
			t.Fatal(a)
		}
	}
}
