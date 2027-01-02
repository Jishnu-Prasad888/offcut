package render

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"offcut/internal/scene"
)

// A browser drops every open request when a network comes or goes. With one
// request in nine broken, each picture must still arrive, once and in order.
// It needs a browser engine of its own, so it runs in a process of its own.
func TestSceneShaky(t *testing.T) {
	if os.Getenv("OFFCUT_SHAKY") == "" {
		c := exec.Command(os.Args[0], "-test.run=^TestSceneShaky$", "-test.v")
		c.Env = append(os.Environ(), "OFFCUT_SHAKY=1")
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, b)
		} else if strings.Contains(string(b), "--- SKIP") {
			t.Skip("no browser")
		}
		return
	}
	scene.Shaky = 9
	defer scene.Close()
	d := t.TempDir()
	p := sceneProject(t, `const s = stage({}); const w = type('hi', { font: 'anton' })
function draw(t) { const g = Math.round(t * fps) * 4 + 20; ctx.fillStyle = 'rgb(' + g + ',' + g + ',' + g + ')'; ctx.fillRect(0, 0, W, H) }`, nil)
	out := filepath.Join(d, "a.mp4")
	if _, err := Export(context.Background(), p, Job{Preset: "standard", Out: out, CacheIn: d}, func(float64, string) {}); err != nil {
		t.Fatal(err)
	}
	b := ff(t, "-i", out, "-vf", "scale=1:1:flags=area,format=gray", "-f", "rawvideo", "-")
	if len(b) < 20 {
		t.Fatal("only", len(b), "pictures")
	}
	for i := 1; i < min(len(b), 50); i++ {
		if d := int(b[i]) - int(b[i-1]); d < 2 || d > 6 {
			t.Errorf("picture %d is out of place: %d after %d", i, b[i], b[i-1])
		}
	}
}
