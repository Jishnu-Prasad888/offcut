package render

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"offcut/internal/graphic"
	"offcut/internal/project"
	"offcut/internal/scene"
)

func sceneProject(t *testing.T, code string, vals map[string]string) *project.Project {
	t.Helper()
	if scene.Browser() == "" {
		t.Skip("no browser to draw with")
	}
	project.Footage = graphic.Footage
	s, err := project.Create(t.TempDir(), "scene", 320, 180, 30)
	if err != nil {
		t.Fatal(err)
	}
	at, d := 0.0, 1.0
	if _, err := s.Apply(project.Actor{}, "", []project.Op{{Op: "graphic.add", Text: code, Values: vals, At: &at, Duration: &d}}); err != nil {
		t.Fatal(err)
	}
	p, _ := s.Get()
	return p
}

func pixel(t *testing.T, p *project.Project, at float64, x, y int) [3]int {
	t.Helper()
	f := filepath.Join(t.TempDir(), "a.png")
	ctx, stop := context.WithTimeout(context.Background(), 40*time.Second)
	defer stop()
	if err := Frame(ctx, p, at, 0, f); err != nil {
		t.Fatal(err)
	}
	r, _ := os.Open(f)
	defer r.Close()
	m, err := png.Decode(r)
	if err != nil {
		t.Fatal(err)
	}
	b := m.Bounds()
	a, g, c, _ := m.At(x*b.Dx()/320, y*b.Dy()/180).RGBA()
	return [3]int{int(a >> 8), int(g >> 8), int(c >> 8)}
}

func near(a, b [3]int) bool {
	for i := range a {
		if d := a[i] - b[i]; d > 8 || d < -8 {
			return false
		}
	}
	return true
}

// The picture is the right way up, at the right time, with the values given.
func TestSceneDraws(t *testing.T) {
	p := sceneProject(t, `// {{c|#ff0000}} {{k|1|0..4}}
function draw(t) { ctx.fillStyle = v.c; ctx.fillRect(0, 0, W / 2, H / 2); ctx.fillStyle = t > 0.5 ? '#0000ff' : '#00ff00'; ctx.fillRect(W / 2, H / 2, W, H); if (v.k === 2) { ctx.fillStyle = '#ffffff'; ctx.fillRect(W / 2, 0, W, H / 2) } }`, map[string]string{"c": "#ff8000", "k": "2"})
	for _, c := range []struct {
		t    float64
		x, y int
		want [3]int
	}{{0.1, 60, 40, [3]int{255, 128, 0}}, {0.1, 240, 140, [3]int{0, 255, 0}}, {0.8, 240, 140, [3]int{0, 0, 255}}, {0.1, 240, 40, [3]int{255, 255, 255}}, {0.1, 60, 140, [3]int{0, 0, 0}}} {
		if got := pixel(t, p, c.t, c.x, c.y); !near(got, c.want) {
			t.Errorf("at %.1fs, %d,%d: got %v, want %v", c.t, c.x, c.y, got, c.want)
		}
	}
}

// Someone else's project may hold any code, so the sandbox must give it nothing.
func TestSceneSandbox(t *testing.T) {
	p := sceneProject(t, `const bad = []
const no = async (n, f) => { try { await f(); bad.push(n) } catch {} }
await no('network', () => fetch('https://example.com', { mode: 'no-cors' }))
await no('local', () => fetch('http://127.0.0.1:1/'))
await no('storage', () => localStorage.length)
await no('cookie', () => document.cookie)
await no('parent', () => parent.document.body)
await no('image', () => new Promise((a, b) => { const i = new Image(); i.onload = a; i.onerror = b; i.src = 'http://' + location.host + '/favicon.ico' }))
if (bad.length) throw new Error('reached: ' + bad)
function draw() { ctx.fillStyle = '#00ff00'; ctx.fillRect(0, 0, W, H) }`, nil)
	if got := pixel(t, p, 0, 100, 100); !near(got, [3]int{0, 255, 0}) {
		t.Error(got)
	}
}

func TestSceneMistakes(t *testing.T) {
	for code, want := range map[string]string{
		"const a = 1\nfunction draw(t) {\n  nothing.here()\n}":                                 "nothing is not defined (line 3)",
		"const s = shader('vec4 image(vec2 uv){ return vec4(1.) }')\nfunction draw(t) { s() }": "shader",
		"function draw(t) { return new Promise(() => {}) ":                                     "scene stopped",
	} {
		p := sceneProject(t, code, nil)
		err := Frame(context.Background(), p, 0, 0, filepath.Join(t.TempDir(), "a.png"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", code, err, want)
		}
	}
}

// Every scene people can pick draws, with footage missing and in an upright frame.
func TestSceneTemplates(t *testing.T) {
	for _, id := range graphic.Scenes {
		t.Run(id, func(t *testing.T) {
			if graphic.Poster(id) == nil {
				t.Error("no picture for its tile")
			}
			p := sceneProject(t, graphic.Find(id), nil)
			p.Width, p.Height = 180, 320
			ctx, stop := context.WithTimeout(context.Background(), 40*time.Second)
			defer stop()
			if err := Frame(ctx, p, 0.6, 0, filepath.Join(t.TempDir(), "a.png")); err != nil {
				t.Error(err)
			}
		})
	}
}

// A scene that never finishes is given up on, and the next one still draws.
func TestSceneStuck(t *testing.T) {
	was := scene.Patience
	scene.Patience = 3 * time.Second
	defer func() { scene.Patience = was }()
	p := sceneProject(t, "function draw(t) { while (true) {} }", nil)
	err := Frame(context.Background(), p, 0, 0, filepath.Join(t.TempDir(), "a.png"))
	if err == nil || !strings.Contains(err.Error(), "never ends") {
		t.Fatal(err)
	}
	p = sceneProject(t, "function draw(t) { ctx.fillStyle = '#00ff00'; ctx.fillRect(0, 0, W, H) }", nil)
	if got := pixel(t, p, 0, 100, 100); !near(got, [3]int{0, 255, 0}) {
		t.Error(got)
	}
}

// A scene that breaks halfway must fail the export, not hold its last picture.
func TestSceneBreaksHalfway(t *testing.T) {
	p := sceneProject(t, "function draw(t) { if (t > 0.4) throw new Error('ran out'); ctx.fillStyle = '#00ff00'; ctx.fillRect(0, 0, W, H) }", nil)
	d := t.TempDir()
	j := Job{Preset: "standard", Out: filepath.Join(d, "a.mp4"), CacheIn: d}
	if _, err := Export(context.Background(), p, j, func(float64, string) {}); err == nil || !strings.Contains(err.Error(), "ran out") {
		t.Error("want the script's own error, got", err)
	}
}
