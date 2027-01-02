package scene

import "testing"

func TestSource(t *testing.T) {
	for in, want := range map[string][3]any{"m3": {"m3", 0.0, 1.0}, "m3@2.5": {"m3", 2.5, 1.0}, "m3@2.5*0.5": {"m3", 2.5, 0.5}, "m3*2": {"m3", 0.0, 2.0}, "": {"", 0.0, 1.0}} {
		if id, a, s := Source(in); id != want[0] || a != want[1] || s != want[2] {
			t.Error(in, id, a, s)
		}
	}
}
