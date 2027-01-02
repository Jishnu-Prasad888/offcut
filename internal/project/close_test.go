package project

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A closed project must leave its files alone: somebody else may have them open.
func TestCloseStopsSaving(t *testing.T) {
	d := filepath.Join(t.TempDir(), "p")
	s, err := Create(d, "p", 320, 180, 30)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(Actor{}, "x", []Op{{Op: "color.add", At: F(0), Duration: F(3), Track: "V1", Set: map[string]any{"fill": "#323232"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, FileName)
	if b, _ := os.ReadFile(f); len(b) == 0 {
		t.Fatal("closing did not save")
	}
	if err := os.WriteFile(f, []byte("newer"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	if b, _ := os.ReadFile(f); string(b) != "newer" {
		t.Fatal("a closed project was written again")
	}
}
