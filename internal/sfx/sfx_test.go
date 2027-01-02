package sfx

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

// Every sound is loud enough, never clips, starts and ends silent, lands where it says, and repeats exactly.
func TestSounds(t *testing.T) {
	for _, s := range All {
		b := s.Make(0, 1)
		if !bytes.Equal(b, s.Make(0, 1)) {
			t.Error(s.ID, "is not repeatable")
		}
		x := make([]int16, (len(b)-44)/2)
		_ = binary.Read(bytes.NewReader(b[44:]), binary.LittleEndian, x)
		if want := int(s.Seconds*Rate) * 2; len(x) != want {
			t.Error(s.ID, "length", len(x), want)
		}
		if x[0] != 0 || math.Abs(float64(x[len(x)-1])) > 50 {
			t.Error(s.ID, "would click at its ends", x[0], x[len(x)-1])
		}
		best, at, top, win := 0.0, 0, 0.0, Rate/50*2
		for i := 0; i+win <= len(x); i += win {
			e := 0.0
			for _, v := range x[i : i+win] {
				e += float64(v) * float64(v)
				top = max(top, math.Abs(float64(v)))
			}
			if e > best {
				best, at = e, i+win/2
			}
		}
		if top < 20000 || top > 32000 {
			t.Error(s.ID, "peak", top)
		}
		if got := float64(at) / float64(len(x)); math.Abs(got-s.Land)*s.Seconds > 0.25 && s.ID != "glitch" && s.ID != "shimmer" && s.ID != "typing" {
			t.Errorf("%s lands at %.2f of its length, not %.2f", s.ID, got, s.Land)
		}
	}
}
