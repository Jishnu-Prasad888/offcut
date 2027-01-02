package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDamagedFileFallsBack(t *testing.T) {
	d := t.TempDir()
	s, err := Create(d, "Trip", 640, 360, 30)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(Actor{Name: "you"}, "", []Op{{Op: "color.add"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, FileName)
	if err := os.WriteFile(f, []byte(`{"name": "Tr`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err = Open(d)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Get(); p.Name != "Trip" {
		t.Fatal(p.Name)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "damaged-"+FileName)); string(b) != `{"name": "Tr` {
		t.Fatal("the damaged file should be kept")
	}
}

func TestSaveFailureIsReported(t *testing.T) {
	d := t.TempDir()
	s, err := Create(d, "Trip", 640, 360, 30)
	if err != nil {
		t.Fatal(err)
	}
	var got []error
	s.OnSave = func(e error) { got = append(got, e) }
	hidden := filepath.Join(d, ".offcut")
	if err := os.Rename(hidden, hidden+"x"); err != nil {
		t.Fatal(err)
	}
	if s.Save() == nil {
		t.Fatal("should fail")
	}
	if err := os.Rename(hidden+"x", hidden); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] == nil || got[1] != nil {
		t.Fatal(got)
	}
	s.Close()
}

// Undo must still work after the project is closed and opened again.
func TestUndoSurvivesReopening(t *testing.T) {
	d := t.TempDir()
	you := Actor{Name: "you"}
	s, err := Create(d, "Trip", 640, 360, 30)
	if err != nil {
		t.Fatal(err)
	}
	do := func(o ...Op) Result {
		t.Helper()
		r, err := s.Apply(you, "", o)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	again := func() {
		t.Helper()
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if s, err = Open(d); err != nil {
			t.Fatal(err)
		}
	}
	id := do(Op{Op: "color.add", At: F(0), Duration: F(2)}).Created[0][0]
	do(Op{Op: "track.add", Kind: "video"})
	do(Op{Op: "project.set", Set: map[string]any{"width": 1080.0, "height": 1920.0}})
	do(Op{Op: "clip.set", ID: id, Set: map[string]any{"opacity": 0.5}})
	again()
	p0, _ := s.Get()
	for range 4 {
		r, err := s.Undo("you")
		if err != nil || r.Kept != 0 {
			t.Fatal(r, err)
		}
		again()
	}
	find := func(p *Project) *Clip { _, c := p.FindClip(id); return c }
	if p, _ := s.Get(); p.Width != 640 || len(p.Tracks) != len(p0.Tracks)-1 || find(p) != nil {
		t.Fatal("not everything was taken back", p.Width, len(p.Tracks), len(p0.Tracks))
	}
	for range 4 {
		if r, err := s.Redo("you"); err != nil || r.Kept != 0 {
			t.Fatal(r, err)
		}
	}
	if p, _ := s.Get(); p.Width != 1080 || find(p) == nil || find(p).Opacity != 0.5 {
		t.Fatal("redo after reopening")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// a project changed by something else gets no history, rather than a wrong one
	f := filepath.Join(d, FileName)
	b, _ := os.ReadFile(f)
	if err := os.WriteFile(f, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(d); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo("you"); err == nil {
		t.Fatal("the history belongs to another version of the file")
	}
}
