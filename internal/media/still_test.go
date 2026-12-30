package media

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"os/exec"
	"path/filepath"
	"testing"
)

// Every frame has its own grey, so the picture says which frame it is.
func TestStillIsTheExactFrame(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	d := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	ctx := context.Background()
	for _, fps := range []string{"30", "24", "30000/1001"} {
		f := filepath.Join(d, "a"+fps[:2]+fmt.Sprint(len(fps))+".mp4")
		// the sound runs a second longer than the picture
		if _, err := Run(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=320x180:r="+fps+":d=1.5,format=gray,geq=lum='20+N*4',format=yuv420p", "-f", "lavfi", "-i", "sine=d=2.5", "-crf", "8", f); err != nil {
			t.Fatal(err)
		}
		m, err := Probe(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		grey := func(at float64) int {
			b, err := Still(ctx, m, at)
			if err != nil {
				t.Fatal(at, err)
			}
			im, err := jpeg.Decode(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			r, _, _, _ := im.At(160, 90).RGBA()
			return int(r >> 8)
		}
		first := grey(0)
		step := float64(grey(20.5/m.FPS)-first) / 20
		if step < 3 {
			t.Fatal("frames look alike", step)
		}
		for _, n := range []int{1, 2, 7, 13, 29, 34} {
			for _, part := range []float64{0, 0.5, 0.9} {
				if got := float64(grey((float64(n)+part)/m.FPS)-first) / step; got < float64(n)-0.4 || got > float64(n)+0.4 {
					t.Errorf("%s fps: frame %d (+%.1f) shows frame %.1f", fps, n, part, got)
				}
			}
		}
		if grey(2.3) <= grey(1.2) {
			t.Error("past the end should show the last frame")
		}
	}
}
