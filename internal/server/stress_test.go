package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"offcut/internal/app"
	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/render"
)

func send(t *testing.T, v *Server, path string, in, out any) int {
	b, _ := json.Marshal(in)
	r, _ := http.NewRequest("POST", v.URL+path, bytes.NewReader(b))
	r.Header.Set("Authorization", "Bearer "+v.Token)
	x, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Error(err)
		return 0
	}
	defer x.Body.Close()
	if out != nil {
		_ = json.NewDecoder(x.Body).Decode(out)
	}
	return x.StatusCode
}

// Projects are opened, edited, exported, handed to an agent and closed while
// all of that is still going on. Nothing may crash, hang or lose the edits.
func TestSwitchingProjectsUnderLoad(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	v, _, d := start(t)
	clip := filepath.Join(d, "a.mp4")
	if _, err := media.Run(context.Background(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:d=3", "-f", "lavfi", "-i", "sine=d=3", "-pix_fmt", "yuv420p", clip); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for round := range 6 {
			dir := filepath.Join(d, fmt.Sprintf("r%d", round))
			st, err := project.Create(dir, "r", 640, 360, 30)
			if err != nil {
				t.Error(err)
				return
			}
			s := v.Use(st)
			you := project.Actor{Name: "you"}
			if _, _, err := s.Import(context.Background(), you, []string{clip}); err != nil {
				t.Error(err)
				return
			}
			var wg sync.WaitGroup
			for i := range 8 {
				wg.Go(func() {
					at := float64(i * 3)
					if _, err := st.Apply(you, "", []project.Op{{Op: "clip.add", Media: "m1", Track: "V1", At: &at}}); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Go(func() { _, _ = s.Ask("claude", "add a title", app.Scope{}, "") })
			wg.Go(func() { _, _ = s.StartExport(render.Job{Out: filepath.Join(dir, "x.mp4")}) })
			wg.Go(func() {
				r, _ := http.NewRequest("GET", v.URL+"/api/state", nil)
				r.Header.Set("Authorization", "Bearer "+v.Token)
				if x, err := http.DefaultClient.Do(r); err == nil {
					x.Body.Close()
				}
			})
			wg.Wait()
			time.Sleep(time.Duration(round*40) * time.Millisecond)
		}
		v.Leave()
	}()
	select {
	case <-done:
	case <-time.After(90 * time.Second):
		t.Fatal("stuck")
	}
	for round := range 6 {
		st, err := project.Open(filepath.Join(d, fmt.Sprintf("r%d", round)))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		p, _ := st.Get()
		for _, c := range p.FindTrack("V1").Clips {
			if c.MediaID == "m1" {
				n++
			}
		}
		if n != 8 {
			t.Errorf("round %d kept %d of 8 clips", round, n)
		}
		st.Close()
	}
}

func TestBrowseAndCheck(t *testing.T) {
	v, _, d := start(t)
	home := filepath.Join(d, "home")
	_ = os.MkdirAll(filepath.Join(home, "Videos", "trip"), 0o755)
	_ = os.WriteFile(filepath.Join(home, "Videos", "trip", project.FileName), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(home, "Videos", ".hidden"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(home, "Videos", "a.mp4"), []byte("abc"), 0o644)
	t.Setenv("HOME", home)
	var l struct {
		Dir, Up string
		Entries []entry
	}
	if c := send(t, v, "/api/browse", map[string]string{}, &l); c != 200 || l.Dir != filepath.Join(home, "Videos") || l.Up != home {
		t.Fatal(c, l)
	}
	if len(l.Entries) != 2 || !l.Entries[0].Project || l.Entries[1].Name != "a.mp4" || l.Entries[1].Size != 3 {
		t.Fatalf("%+v", l.Entries)
	}
	if c := send(t, v, "/api/browse", map[string]string{"dir": filepath.Join(home, "nope")}, nil); c == 200 {
		t.Fatal("a missing folder must be an error")
	}
	for body, want := range map[string]string{`echo '{"loggedIn":false}'; exit 1`: "out", `echo '{"loggedIn":true}'`: "in", `echo huh`: "unknown"} {
		_ = os.WriteFile(filepath.Join(d, "bin", "claude"), []byte("#!/bin/sh\n"+body+"\n"), 0o755)
		var r struct{ State string }
		if send(t, v, "/api/agent/check", map[string]string{"agent": "claude"}, &r); r.State != want {
			t.Errorf("%s: got %s", body, r.State)
		}
	}
}
