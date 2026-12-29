package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/tools"
)

func TestShorterKeepsWordsAndTime(t *testing.T) {
	w := media.Word{From: 2, To: 12, Text: strings.TrimSpace(strings.Repeat("some words that go on ", 9))}
	got := shorter(w, 80)
	var words []string
	at := w.From
	for _, x := range got {
		if x.From != at || x.To <= x.From || len(x.Text) > 100 {
			t.Fatalf("%+v", got)
		}
		at = x.To
		words = append(words, x.Text)
	}
	if len(got) < 3 || at != w.To || strings.Join(words, " ") != w.Text {
		t.Fatalf("%+v", got)
	}
}

// Captions must land where the words are heard after trimming and speeding up,
// leave out music and cut words, and replace the ones from last time.
func TestCaptionFollowsTheEdit(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs ffmpeg and a shell")
	}
	d := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	t.Setenv("OFFCUT_TOOLS", filepath.Join(d, "tools"))
	st, err := project.Create(filepath.Join(d, "p"), "p", 1280, 720, 30)
	if err != nil {
		t.Fatal(err)
	}
	s := Start(st, nil, false)
	defer s.Close()
	ctx, you := context.Background(), project.Actor{Name: "you"}
	wav := filepath.Join(d, "a.wav")
	if _, err := media.Run(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=10", wav); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Import(ctx, you, []string{wav}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Caption(ctx, you, "", nil); err == nil {
		t.Fatal("an empty timeline has nothing to caption")
	}
	two, eight, at := 2.0, 8.0, 5.0
	if _, err := st.Apply(you, "", []project.Op{{Op: "clip.add", Media: "m1", Track: "A1", At: &at, In: &two, Out: &eight, Set: map[string]any{"speed": 2.0}}}); err != nil {
		t.Fatal(err)
	}
	if exec.Command("sh", "-c", "command -v whisper whisper-cli").Run() != nil {
		if _, err := s.Caption(ctx, you, "", nil); err == nil || !strings.Contains(err.Error(), "one-time download") {
			t.Fatal("should say how to set captions up", err)
		}
	}
	// a stand-in that writes what whisper-cli writes
	bin := filepath.Join(tools.Dir(), "captions-b5907")
	_ = os.MkdirAll(bin, 0o755)
	_ = os.WriteFile(filepath.Join(bin, "model.bin"), []byte("x"), 0o644)
	js := `{"transcription":[{"offsets":{"from":0,"to":1900},"text":" cut away"},{"offsets":{"from":3000,"to":5000},"text":" Hello there"},{"offsets":{"from":5000,"to":6000},"text":" [Music]"},{"offsets":{"from":6000,"to":8000},"text":" goodbye"}]}`
	sh := "#!/bin/sh\nwhile [ \"$1\" != -of ]; do shift; done\ncat > \"$2.json\" <<'J'\n" + js + "\nJ\n"
	if err := os.WriteFile(filepath.Join(bin, "whisper-cli"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if n, err := s.Caption(ctx, you, "", nil); err != nil || n != 2 {
			t.Fatal(n, err)
		}
	}
	p, _ := st.Get()
	_, cs, _ := captionTrack(p)
	if len(cs) != 2 || cs[0].Text.Content != "Hello there" || cs[0].Start != 5.5 || cs[0].End() != 6.5 || cs[1].Start != 7 {
		t.Fatalf("%+v", cs)
	}
}

func TestSample(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	d := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	for _, want := range []string{"Offcut sample", "Offcut sample 2"} {
		st, err := Sample(context.Background(), d)
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := st.Get(); len(p.Media) != 4 || st.Dir != filepath.Join(d, want) {
			t.Fatal(st.Dir, len(p.Media))
		}
		st.Close()
	}
}
