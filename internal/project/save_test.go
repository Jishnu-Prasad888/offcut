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
