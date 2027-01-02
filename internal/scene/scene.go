// Package scene draws clips that are written in code: 3D, shaders, particles and
// moving type, with footage inside them. The code runs in a sandbox in a browser.
// The preview shows that sandbox directly. For an export, a browser without a
// window draws every frame and hands it over.
package scene

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"offcut/internal/fonts"
	"offcut/internal/graphic"
	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/tools"
)

//go:embed runtime.js
var runtimeJS []byte

//go:embed host.js
var hostJS []byte

//go:embed three.js
var threeJS []byte

// Version changes when the same code would draw something else, so old pieces of an export are not reused.
var Version = func() string {
	h := sha256.Sum256(append(append([]byte{}, runtimeJS...), threeJS...))
	return hex.EncodeToString(h[:6])
}()

// Static serves the sandbox and what it may load. None of it is secret.
func Static(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*") // the sandbox has no origin of its own
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	switch p := strings.TrimPrefix(r.URL.Path, "/scene/"); {
	case p == "frame":
		// No network but this folder, no storage, no way to the page around it.
		src := "http://" + r.Host + "/scene/"
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' "+src+"; font-src "+src+"; connect-src "+src+"; img-src blob: data:; style-src 'unsafe-inline'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><style>html,body{margin:0;height:100%%;overflow:hidden;background:transparent}</style><body><script>%s</script>", runtimeJS)
	case p == "three.js":
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(threeJS)
	case strings.HasPrefix(p, "poster/"):
		b := graphic.Poster(filepath.Base(p))
		if b == nil {
			http.Error(w, "no such picture", 404)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(b)
	case strings.HasPrefix(p, "font/"):
		b, err := fonts.FS.ReadFile(filepath.Base(p) + ".ttf")
		if err != nil {
			http.Error(w, "no such font", 404)
			return
		}
		w.Header().Set("Content-Type", "font/ttf")
		w.Header().Set("Cache-Control", "max-age=86400")
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

// Setup is what the sandbox needs to know before it can draw.
type Setup struct {
	Code   string         `json:"code"`
	Values map[string]any `json:"values"`
	Inputs []string       `json:"inputs"`
	Fonts  []string       `json:"fonts"`
	W      float64        `json:"w"` // the scene's own units: the short side of the frame is 1080
	H      float64        `json:"h"`
	K      float64        `json:"k"` // pixels for each unit
	End    float64        `json:"end"`
	FPS    float64        `json:"fps"`
	PW     int            `json:"pw"` // the picture in pixels
	PH     int            `json:"ph"`
	Base   string         `json:"base"`
	Pixels bool           `json:"pixels"`
}

// Values fills in the fields a scene declares, as numbers and words. Footage is named in Inputs instead.
func Values(src string, given map[string]string) (vals map[string]any, inputs map[string]string) {
	vals, inputs = map[string]any{}, map[string]string{}
	for _, f := range graphic.Fields(src) {
		v, ok := given[f.Name]
		if !ok {
			v = f.Default
		}
		switch f.Kind {
		case "number":
			n, err := strconv.ParseFloat(v, 64)
			if err != nil {
				n, _ = strconv.ParseFloat(f.Default, 64)
			}
			vals[f.Name] = n
		case "media":
			if inputs[f.Name] = strings.TrimPrefix(v, "media:"); v == graphic.Small {
				inputs[f.Name] = ""
			}
		default:
			vals[f.Name] = v
		}
	}
	return
}

// Source reads "m3@2.5*0.5": a file, where to start in it, and how fast to play it.
func Source(v string) (id string, start, speed float64) {
	speed = 1
	if i := strings.LastIndex(v, "*"); i > 0 {
		if n, err := strconv.ParseFloat(v[i+1:], 64); err == nil && n > 0 && n <= 20 {
			v, speed = v[:i], n
		}
	}
	if i := strings.LastIndex(v, "@"); i > 0 {
		if n, err := strconv.ParseFloat(v[i+1:], 64); err == nil && n >= 0 {
			v, start = v[:i], n
		}
	}
	return v, start, speed
}

type feed struct {
	Name  string `json:"name"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Still bool   `json:"still"`
	args  []string
}

// Shot is one stretch of one scene to draw.
type Shot struct {
	setup Setup
	feeds []feed
	t     float64
	n     int
	w, h  int
	fail  error
}

type job struct {
	Run   string  `json:"run"`
	Init  Setup   `json:"init"`
	Feeds []feed  `json:"feeds"`
	T     float64 `json:"t"`
	N     int     `json:"n"`

	shot *Shot
	mu   sync.Mutex
	cond *sync.Cond
	px   map[int][]byte
	next int
	err  error
	done bool

	ctx   context.Context // ends with the job, and the programs reading footage with it
	pipes map[string]io.Reader
	by    string          // which copy of the page took it
	had   map[string]*had // the last picture given of each footage
}

// engine is the browser and the small server it talks to. One serves the whole program.
type engine struct {
	mu    sync.Mutex
	base  string // http://127.0.0.1:port
	key   string
	shots map[string]*Shot
	jobs  map[string]*job
	queue chan *job
	cmd   *exec.Cmd
	stop  func()
	dir   string
	busy  int
	idle  *time.Timer
	seen  time.Time // when the browser last asked for work
	tries int       // ways of drawing that did not work out: the fast card, then any card, then none
}

var (
	one     *engine
	oneOnce sync.Once
	oneErr  error
)

func get() (*engine, error) {
	oneOnce.Do(func() {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			oneErr = err
			return
		}
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		one = &engine{base: "http://" + l.Addr().String(), key: hex.EncodeToString(b), shots: map[string]*Shot{}, jobs: map[string]*job{}, queue: make(chan *job, 256)}
		// No time limits: the browser opens connections early, and one closed under it fails a request.
		go func() { _ = (&http.Server{Handler: one.routes()}).Serve(l) }()
	})
	return one, oneErr
}

// Plain takes this run's address out of ffmpeg arguments, so the same picture has the same name tomorrow.
func Plain(s string) string {
	if one == nil {
		return s
	}
	return strings.ReplaceAll(s, one.base+"/"+one.key, "scene:"+Version)
}

// Input registers a stretch of a scene and returns ffmpeg arguments that read it. Nothing is drawn until ffmpeg asks.
func Input(p *project.Project, c *project.Clip, local, dur float64, w, h int) ([]string, error) {
	e, err := get()
	if err != nil {
		return nil, err
	}
	end := c.Graphic.Length
	if end == 0 {
		end = c.Duration
	}
	vals, ins := Values(c.Graphic.SVG, c.Graphic.Values)
	s := &Shot{t: c.In + local, n: max(1, int(dur*p.FPS+0.5)), w: w, h: h}
	u := float64(min(p.Width, p.Height)) / 1080
	s.setup = Setup{Code: c.Graphic.SVG, Values: vals, Inputs: []string{}, Fonts: fonts.Names(), W: float64(p.Width) / u, H: float64(p.Height) / u, K: float64(w) / (float64(p.Width) / u), End: end, FPS: p.FPS, PW: w, PH: h, Pixels: true}
	small := map[string]bool{}
	for _, f := range graphic.Fields(c.Graphic.SVG) {
		small[f.Name] = f.Default == graphic.Small
	}
	for name, v := range ins {
		s.setup.Inputs = append(s.setup.Inputs, name)
		id, start, speed := Source(v)
		if id == "" {
			continue
		}
		m := p.FindMedia(id)
		if m == nil || m.Kind == "audio" {
			return nil, fmt.Errorf("the scene's %s needs a video or picture: there is no %q in the project", name, id)
		}
		side := max(w, h)
		if small[name] {
			side = side * 2 / 5
		}
		k := min(1, float64(side)/float64(max(m.Width, m.Height)))
		f := feed{Name: name, W: max(2, int(float64(m.Width)*k)&^1), H: max(2, int(float64(m.Height)*k)&^1), Still: m.Kind == "image"}
		vf := fmt.Sprintf("scale=%d:%d:%s:out_range=pc", f.W, f.H, media.InMatrix(m))
		if f.Still {
			f.args = []string{"-v", "error", "-i", "file:" + m.Path, "-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:%d", f.W, f.H)}
		} else {
			at := start + s.t*speed
			last := max(0, m.Duration-1.5/max(m.FPS, 1)) // past its end, the last picture stays
			f.args = []string{"-v", "error", "-ss", fmt.Sprintf("%.5f", max(0, min(at, last)-0.002)), "-i", "file:" + m.Path, "-an", "-frames:v", fmt.Sprint(s.n),
				"-vf", fmt.Sprintf("setpts=(PTS-STARTPTS)/%g,fps=%g:start_time=0,%s,tpad=stop_mode=clone:stop_duration=%.3f", speed, p.FPS, vf, dur+1)}
		}
		f.args = append(f.args, "-f", "rawvideo", "-pix_fmt", "rgba", "-")
		s.feeds = append(s.feeds, f)
	}
	sum := sha256.New()
	_ = json.NewEncoder(sum).Encode([]any{s.setup, s.feeds, s.t, s.n, w, h})
	for _, f := range s.feeds {
		fmt.Fprintln(sum, f.args)
	}
	for _, v := range ins {
		if id, _, _ := Source(v); id != "" {
			fmt.Fprintln(sum, media.Key(p.FindMedia(id).Path))
		}
	}
	id := hex.EncodeToString(sum.Sum(nil)[:16])
	s.setup.Base = e.base
	e.mu.Lock()
	e.shots[id] = s
	e.mu.Unlock()
	return []string{"-f", "rawvideo", "-pixel_format", "rgba", "-video_size", fmt.Sprintf("%dx%d", w, h), "-framerate", fmt.Sprintf("%g", p.FPS), "-i", e.base + "/" + e.key + "/out/" + id}, nil
}

// Trouble gives the reason a scene among these ffmpeg arguments could not be drawn, in place of ffmpeg's own words.
func Trouble(args []string) error {
	if one == nil {
		return nil
	}
	one.mu.Lock()
	defer one.mu.Unlock()
	for _, a := range args {
		if _, id, ok := strings.Cut(a, one.key+"/out/"); ok {
			if s := one.shots[id]; s != nil && s.fail != nil && !errors.Is(s.fail, context.Canceled) { // cancelled: ffmpeg had all it wanted
				return s.fail
			}
		}
	}
	return nil
}

// Shaky breaks one request in so many, for tests.
var Shaky int64

type nowhere struct{ h http.Header }

func (t nowhere) Header() http.Header         { return t.h }
func (t nowhere) Write(b []byte) (int, error) { return len(b), nil }
func (t nowhere) WriteHeader(int)             {}

func (e *engine) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /scene/", Static)
	mux.HandleFunc("GET /"+e.key+"/{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<!doctype html><body><script type=module>%s</script>", hostJS)
	})
	mux.HandleFunc("GET /"+e.key+"/next", func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		e.seen = time.Now()
		e.mu.Unlock()
		select {
		case j := <-e.queue:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(j)
			time.AfterFunc(3*time.Second, func() { // offered again if it never arrived
				j.mu.Lock()
				lost := j.by == "" && !j.done && j.err == nil
				j.mu.Unlock()
				if lost {
					e.queue <- j
				}
			})
		case <-time.After(20 * time.Second):
			w.WriteHeader(204)
		case <-r.Context().Done():
		}
	})
	with := func(f func(http.ResponseWriter, *http.Request, *job)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			e.mu.Lock()
			j := e.jobs[r.PathValue("run")]
			e.mu.Unlock()
			if j == nil {
				http.Error(w, "over", 410)
				return
			}
			f(w, r, j)
		}
	}
	mux.HandleFunc("GET /"+e.key+"/got/{run}", with(func(w http.ResponseWriter, r *http.Request, j *job) {
		j.mu.Lock()
		defer j.mu.Unlock()
		if by := r.URL.Query().Get("by"); j.by == "" {
			j.by = by
		} else if j.by != by {
			w.WriteHeader(410)
		}
	}))
	mux.HandleFunc("GET /"+e.key+"/feed/{run}", with(func(w http.ResponseWriter, r *http.Request, j *job) {
		for _, f := range j.shot.feeds {
			if f.Name == r.URL.Query().Get("name") {
				n, _ := strconv.Atoi(r.URL.Query().Get("n"))
				if b, err := j.feed(f, n); err == io.EOF {
					w.WriteHeader(204) // the footage is over: the last picture stays
				} else if err != nil {
					j.stop(fmt.Errorf("the footage for %s could not be read", f.Name))
					http.Error(w, "footage", 500)
				} else {
					_, _ = w.Write(b)
				}
				return
			}
		}
		http.NotFound(w, r)
	}))
	mux.HandleFunc("POST /"+e.key+"/px/{n}/{run}", with(func(w http.ResponseWriter, r *http.Request, j *job) {
		n, _ := strconv.Atoi(r.PathValue("n"))
		b := make([]byte, j.shot.w*j.shot.h*4)
		if _, err := io.ReadFull(r.Body, b); err != nil {
			if r.ContentLength == int64(len(b)) {
				return // the connection broke, and the browser will send it again
			}
			j.stop(errors.New("the scene drew a picture of the wrong size"))
			http.Error(w, "size", 400)
			return
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		if n < j.next {
			return // sent twice
		}
		j.px[n] = b
		j.cond.Broadcast()
	}))
	mux.HandleFunc("GET /"+e.key+"/room/{run}", with(func(w http.ResponseWriter, r *http.Request, j *job) {
		j.mu.Lock()
		defer j.mu.Unlock()
		if len(j.px) > 3 && j.err == nil {
			w.WriteHeader(202)
		}
	}))
	mux.HandleFunc("POST /"+e.key+"/fail/{run}", with(func(w http.ResponseWriter, r *http.Request, j *job) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4000))
		j.stop(fmt.Errorf("the scene stopped: %s", strings.TrimSpace(string(b))))
	}))
	mux.HandleFunc("GET /"+e.key+"/out/{id}", e.out)
	if Shaky == 0 {
		return mux
	}
	var n atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if k := n.Add(1); k%Shaky == 0 && !strings.Contains(r.URL.Path, "/out/") {
			if k%(2*Shaky) == 0 {
				mux.ServeHTTP(nowhere{w.Header()}, r) // done, but the answer is lost
			}
			// A browser quietly asks again when a connection just closes. An
			// answer that contradicts itself is an error that the page sees.
			if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
				_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\n"))
				_ = c.Close()
			}
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// feed gives picture n of some footage. The browser asks for one at a time, and
// for the same one again when the answer was lost on the way.
func (j *job) feed(f feed, n int) ([]byte, error) {
	j.mu.Lock()
	h := j.had[f.Name]
	if h == nil {
		h = &had{n: -1}
		j.had[f.Name] = h
	}
	j.mu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.n != n {
		h.n, h.b = n, make([]byte, f.W*f.H*4)
		h.err = j.read(f, h.b)
	}
	return h.b, h.err
}

type had struct {
	mu  sync.Mutex
	n   int
	b   []byte
	err error
}

// read takes the next picture of some footage.
func (j *job) read(f feed, b []byte) error {
	j.mu.Lock()
	r := j.pipes[f.Name]
	if r == nil {
		if j.done {
			j.mu.Unlock()
			return io.EOF
		}
		cmd := exec.CommandContext(j.ctx, media.Tool("ffmpeg"), f.args...)
		p, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			j.mu.Unlock()
			return err
		}
		context.AfterFunc(j.ctx, func() { _ = cmd.Wait() })
		r = p
		j.pipes[f.Name] = r
	}
	j.mu.Unlock()
	if n, err := io.ReadFull(r, b); err != nil {
		if n == 0 && err == io.EOF {
			return io.EOF
		}
		return errors.New("cut short")
	}
	return nil
}

func (j *job) stop(err error) {
	j.mu.Lock()
	if j.err == nil && !j.done {
		j.err = err
	}
	j.cond.Broadcast()
	j.mu.Unlock()
}

// Patience is how long one picture may take.
var Patience = 40 * time.Second

// out is what ffmpeg reads: the frames one after another, drawn as it asks.
func (e *engine) out(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	s := e.shots[r.PathValue("id")]
	e.mu.Unlock()
	if s == nil {
		http.NotFound(w, r)
		return
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	j := &job{Run: hex.EncodeToString(b), Init: s.setup, Feeds: s.feeds, T: s.t, N: s.n, shot: s, px: map[int][]byte{}, pipes: map[string]io.Reader{}, had: map[string]*had{}}
	ctx, over := context.WithCancel(context.Background())
	defer over()
	j.ctx = ctx
	if j.Feeds == nil {
		j.Feeds = []feed{}
	}
	j.cond = sync.NewCond(&j.mu)
	e.mu.Lock()
	e.jobs[j.Run] = j
	s.fail = nil
	e.mu.Unlock()
	defer func() {
		j.mu.Lock()
		err := j.err
		j.done = true
		j.cond.Broadcast()
		j.mu.Unlock()
		e.mu.Lock()
		delete(e.jobs, j.Run)
		if r.Context().Err() == nil || err != nil {
			s.fail = err
		}
		e.mu.Unlock()
		e.release()
	}()
	if err := e.acquire(); err != nil {
		j.stop(err)
		http.Error(w, err.Error(), 500)
		return
	}
	e.queue <- j
	stop := context.AfterFunc(r.Context(), func() { j.stop(context.Canceled) })
	defer stop()
	row := j.shot.w * 4
	flip := make([]byte, row*j.shot.h)
	for i := 0; i < j.N; i++ {
		late := time.AfterFunc(Patience, func() {
			j.stop(fmt.Errorf("one picture took over %.0f seconds to draw. Look for a loop that never ends", Patience.Seconds()))
			e.mu.Lock()
			e.kill() // it may be stuck for good, and the next scene needs a working one
			e.mu.Unlock()
		})
		j.mu.Lock()
		for j.px[i] == nil && j.err == nil {
			j.cond.Wait()
		}
		p, err := j.px[i], j.err
		delete(j.px, i)
		j.next = i + 1
		j.cond.Broadcast()
		j.mu.Unlock()
		late.Stop()
		if p == nil || err != nil {
			panic(http.ErrAbortHandler) // the deferred part keeps the reason
		}
		for y := 0; y < j.shot.h; y++ { // graphics cards give the bottom row first
			copy(flip[y*row:], p[(j.shot.h-1-y)*row:(j.shot.h-y)*row])
		}
		if _, err := w.Write(flip); err != nil {
			return
		}
	}
}

// Browser finds something that can draw: Chrome or a relative of it.
func Browser() string {
	if b := os.Getenv("OFFCUT_BROWSER"); b != "" {
		return b
	}
	if b := tools.Find("scenes", "chrome-headless-shell"); b != "" {
		return b
	}
	return tools.Browser()
}

var errNoBrowser = errors.New("scenes are drawn by Chrome or a browser like it, and none was found. Set up scenes in Settings or run `offcut setup scenes`, or install Chrome, Chromium, Brave or Edge")

func (e *engine) acquire() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.busy++
	if e.idle != nil {
		e.idle.Stop()
	}
	if e.cmd != nil {
		return nil
	}
	return e.launch()
}

func (e *engine) launch() error {
	b := Browser()
	if b == "" {
		return errNoBrowser
	}
	sweep()
	d, err := os.MkdirTemp("", fmt.Sprintf("offcut-scene-%d-", os.Getpid()))
	if err != nil {
		return err
	}
	a := []string{"--headless=new", "--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-background-networking", "--disable-sync", "--mute-audio", "--hide-scrollbars",
		"--disable-background-timer-throttling", "--max-active-webgl-contexts=200", "--disable-renderer-backgrounding", "--user-data-dir=" + d}
	env, flags := ways()[min(e.tries, len(ways())-1)], gpuFlags
	if e.tries >= len(ways())-1 {
		flags = nil
		a = append(a, "--enable-unsafe-swiftshader", "--use-angle=swiftshader")
	}
	cmd := exec.Command(b, append(append(a, flags...), e.base+"/"+e.key+"/")...)
	cmd.Env = append(os.Environ(), env...)
	stop, err := startTied(cmd)
	if err != nil {
		os.RemoveAll(d)
		return fmt.Errorf("the browser that draws scenes did not start: %w", err)
	}
	e.cmd, e.stop, e.dir, e.seen = cmd, sync.OnceFunc(stop), d, time.Time{}
	stop = e.stop
	began := time.Now()
	go func() {
		_ = cmd.Wait()
		stop()
		wipe(d)
		e.mu.Lock()
		if e.cmd == cmd {
			e.cmd = nil
			for _, j := range e.jobs {
				go j.stop(errors.New("the browser that draws scenes closed by itself"))
			}
		}
		e.mu.Unlock()
	}()
	go func() { // a graphics driver that hangs shows nothing at all: try again without it
		time.Sleep(8 * time.Second)
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.cmd == cmd && e.seen.Before(began) {
			e.cmd = nil
			stop()
			if e.tries < len(ways())-1 {
				e.tries++
				_ = e.launch()
			}
		}
	}()
	return nil
}

func (e *engine) release() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.busy--; e.busy == 0 {
		if e.idle != nil {
			e.idle.Stop()
		}
		e.idle = time.AfterFunc(45*time.Second, func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.busy == 0 {
				e.kill()
			}
		})
	}
}

func (e *engine) kill() {
	if e.cmd != nil {
		e.stop()
		d := e.dir
		e.cmd = nil
		go wipe(d)
	}
}

// wipe removes the browser's folder. Its last processes may still be writing there, so it looks twice.
func wipe(d string) {
	for range 40 {
		_ = os.RemoveAll(d)
		time.Sleep(50 * time.Millisecond)
		if _, err := os.Stat(d); err != nil {
			return
		}
	}
}

// sweep removes folders left by an Offcut that was stopped by force.
func sweep() {
	if _, err := os.Stat("/proc/self"); err != nil {
		return
	}
	ds, _ := filepath.Glob(filepath.Join(os.TempDir(), "offcut-scene-*"))
	for _, d := range ds {
		pid, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(d), "offcut-scene-"), "-")
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		if _, err := os.Stat("/proc/" + pid); err != nil {
			_ = os.RemoveAll(d)
		}
	}
}

// Close ends the browser. Call it before the program ends.
func Close() {
	if one != nil {
		one.mu.Lock()
		cmd, d, stop := one.cmd, one.dir, one.stop
		one.cmd = nil
		one.mu.Unlock()
		if cmd != nil {
			stop()
			wipe(d)
		}
	}
}
