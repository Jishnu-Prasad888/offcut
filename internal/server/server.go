// Package server is the local connection between the interface, the command
// line and the open project. It listens on this machine only, and every request
// must carry a random token.
package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"offcut/internal/app"
	"offcut/internal/cli"
	"offcut/internal/fonts"
	"offcut/internal/graphic"
	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/render"
	"offcut/internal/scene"
	"offcut/internal/sfx"
	"offcut/internal/tools"
)

// Native is what only a real window can do. Nil in the browser.
type Native struct {
	OpenFiles  func() ([]string, error)
	OpenFile   func(title, pattern string) (string, error)
	OpenFolder func(title string) (string, error)
	SaveFile   func(name, dir string) (string, error)
}

type Server struct {
	URL, Token string
	Native     *Native
	UI         fs.FS

	mu   sync.Mutex
	s    *app.Session
	subs map[chan []byte]bool
	http *http.Server
	ctx  context.Context
	stop context.CancelFunc
	inst string
}

func New(ui fs.FS) (*Server, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	addr := "127.0.0.1:0"
	if p := os.Getenv("OFFCUT_PORT"); p != "" {
		addr = "127.0.0.1:" + p
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	v := &Server{URL: "http://" + l.Addr().String(), Token: hex.EncodeToString(b), UI: ui, subs: map[chan []byte]bool{}}
	v.ctx, v.stop = context.WithCancel(context.Background())
	v.http = &http.Server{Handler: v.guard(v.routes()), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = v.http.Serve(l) }()
	return v, nil
}

type instance struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	Dir   string `json:"dir"`
	PID   int    `json:"pid"`
}

func instDir() string { return filepath.Join(app.ConfigDir(), "running") }

func (v *Server) announce(dir string) {
	_ = os.MkdirAll(instDir(), 0o700)
	v.inst = filepath.Join(instDir(), fmt.Sprintf("%d.json", os.Getpid()))
	b, _ := json.Marshal(instance{v.URL, v.Token, dir, os.Getpid()})
	_ = os.WriteFile(v.inst+".tmp", b, 0o600)
	_ = os.Rename(v.inst+".tmp", v.inst)
}

// Find returns the running app that has dir open, or the only one running when dir is "".
func Find(dir string) (url, token, open string, ok bool) {
	es, _ := os.ReadDir(instDir())
	var hits []instance
	for _, e := range es {
		p := filepath.Join(instDir(), e.Name())
		b, err := os.ReadFile(p)
		var i instance
		if err != nil || json.Unmarshal(b, &i) != nil || !strings.HasSuffix(p, ".json") {
			continue
		}
		if dir != "" && i.Dir != dir {
			continue
		}
		c := http.Client{Timeout: 2 * time.Second}
		rq, _ := http.NewRequest("GET", i.URL+"/api/ping", nil)
		rq.Header.Set("Authorization", "Bearer "+i.Token)
		r, err := c.Do(rq)
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) || os.IsTimeout(err) {
				continue
			}
			_ = os.Remove(p) // left behind by a crash
			continue
		}
		r.Body.Close()
		if r.StatusCode == 200 {
			hits = append(hits, i)
		}
	}
	if len(hits) == 0 || (dir == "" && len(hits) > 1) {
		return "", "", "", false
	}
	return hits[0].URL, hits[0].Token, hits[0].Dir, true
}

func (v *Server) Session() *app.Session { v.mu.Lock(); defer v.mu.Unlock(); return v.s }

// Use switches to another project and closes the old one.
func (v *Server) Use(st *project.Store) *app.Session {
	v.mu.Lock()
	old := v.s
	v.s = nil
	v.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	s := app.Start(st, v.emit, true)
	s.URL, s.Token = v.URL, v.Token
	v.mu.Lock()
	v.s = s
	v.mu.Unlock()
	v.announce(s.Dir)
	v.emit(app.Event{Type: "opened", Data: s.Dir})
	return s
}

func (v *Server) Leave() {
	v.mu.Lock()
	old := v.s
	v.s = nil
	v.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if v.inst != "" {
		_ = os.Remove(v.inst)
	}
	v.emit(app.Event{Type: "opened", Data: ""})
}

func (v *Server) Close() {
	v.stop()
	v.Leave()
	_ = v.http.Close()
}

func (v *Server) emit(e app.Event) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for c := range v.subs {
		select {
		case c <- b:
		default: // too far behind: drop it, the page reconnects and reloads
			delete(v.subs, c)
			close(c)
		}
	}
}

func (v *Server) Emit(kind string, data any) { v.emit(app.Event{Type: kind, Data: data}) }

func (v *Server) guard(h http.Handler) http.Handler {
	host := strings.TrimPrefix(v.URL, "http://")
	_, port, _ := strings.Cut(host, ":")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host && r.Host != "localhost:"+port {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o == "wails://localhost" || o == "wails://wails" || o == "wails://wails.localhost" || o == "http://wails.localhost" || o == os.Getenv("OFFCUT_DEV_ORIGIN") && o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
			w.Header().Set("Vary", "Origin")
			if r.Method == http.MethodOptions {
				return
			}
		}
		open := strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasPrefix(r.URL.Path, "/fonts/") || strings.HasPrefix(r.URL.Path, "/scene/") || r.URL.Path == "/favicon.svg"
		if !open {
			t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if t == "" {
				t = r.URL.Query().Get("token")
			}
			if subtle.ConstantTimeCompare([]byte(t), []byte(v.Token)) != 1 {
				http.Error(w, "Open the address that Offcut printed; it includes the access token.", http.StatusUnauthorized)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// Page serves the interface with its connection details filled in.
func (v *Server) Page(native bool) http.Handler {
	files := http.FileServerFS(v.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			if f, ok := strings.CutPrefix(r.URL.Path, "/fonts/"); ok {
				font(w, f)
				return
			}
			files.ServeHTTP(w, r)
			return
		}
		b, err := fs.ReadFile(v.UI, "index.html")
		if err != nil {
			http.Error(w, "The interface is not built. Run `make ui` first.", 500)
			return
		}
		c, _ := json.Marshal(map[string]any{"url": v.URL, "token": v.Token, "native": native})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = w.Write([]byte(strings.Replace(string(b), "/*OFFCUT*/", "window.OFFCUT="+string(c), 1)))
	})
}

func font(w http.ResponseWriter, name string) {
	b, err := fonts.FS.ReadFile(path.Base(name))
	if err != nil {
		http.Error(w, "no such font", 404)
		return
	}
	w.Header().Set("Content-Type", "font/ttf")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(b)
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(400)
		v = map[string]string{"error": err.Error()}
	}
	_ = json.NewEncoder(w).Encode(v)
}

func post[T any](mux *http.ServeMux, p string, f func(ctx context.Context, in T) (any, error)) {
	mux.HandleFunc("POST "+p, func(w http.ResponseWriter, r *http.Request) {
		var in T
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&in); err != nil && err.Error() != "EOF" {
			reply(w, nil, fmt.Errorf("bad request: %w", err))
			return
		}
		out, err := f(r.Context(), in)
		if out == nil {
			out = map[string]bool{"ok": true}
		}
		reply(w, out, err)
	})
}

var errNone = errors.New("no project is open")

func (v *Server) with(f func(s *app.Session) (any, error)) (any, error) {
	s := v.Session()
	if s == nil {
		return nil, errNone
	}
	return f(s)
}

func (v *Server) state() map[string]any {
	set := app.LoadSettings()
	home, _ := os.UserHomeDir()
	st := map[string]any{"open": false, "settings": set, "agents": app.Agents(), "fonts": fonts.All(), "presets": render.Presets, "graphics": graphic.Templates(), "widths": fonts.Widths(), "ffmpeg": render.HasFFmpeg(), "tools": tools.All(), "home": filepath.Join(home, "Videos")}
	var rec []map[string]any
	for _, d := range set.Recents {
		if i, err := os.Stat(filepath.Join(d, project.FileName)); err == nil {
			rec = append(rec, map[string]any{"dir": d, "name": filepath.Base(d), "time": i.ModTime()})
		}
	}
	st["recents"] = rec
	if s := v.Session(); s != nil {
		st["open"], st["dir"], st["update"], st["assets"], st["tasks"], st["exports"] = true, s.Dir, s.Store.Snapshot(), s.Prep.All(), s.Tasks(), s.Exports()
	}
	return st
}

func (v *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", v.Page(false))
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) { reply(w, map[string]bool{"ok": true}, nil) })
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { reply(w, v.state(), nil) })
	mux.HandleFunc("GET /api/events", v.events)
	mux.HandleFunc("GET /scene/", scene.Static)
	mux.HandleFunc("GET /media/{id}/{what}", v.media)
	mux.HandleFunc("GET /api/frame", v.frame)
	mux.HandleFunc("GET /api/mask", func(w http.ResponseWriter, r *http.Request) {
		var m project.Mask
		var c project.Crop
		q := r.URL.Query()
		W, _ := strconv.Atoi(q.Get("w"))
		H, _ := strconv.Atoi(q.Get("h"))
		if json.Unmarshal([]byte(q.Get("m")), &m) != nil || json.Unmarshal([]byte(q.Get("c")), &c) != nil || W < 2 || H < 2 || W > 1024 || H > 1024 {
			http.Error(w, "bad mask", 400)
			return
		}
		f, err := render.PreviewMask(m, c, W, H)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Cache-Control", "max-age=86400")
		http.ServeFile(w, r, f)
	})
	mux.HandleFunc("GET /api/lut", func(w http.ResponseWriter, r *http.Request) {
		n, b, err := media.ReadLUT(r.URL.Query().Get("path"))
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(append([]byte{byte(n), 0, 0, 0}, b...))
	})
	mux.HandleFunc("POST /api/cli", v.cli)
	mux.HandleFunc("GET /api/encoders", func(w http.ResponseWriter, r *http.Request) { reply(w, render.Encoders(), nil) })

	you := project.Actor{Name: "you"}
	post(mux, "/api/ops", func(ctx context.Context, in struct {
		Label string       `json:"label"`
		Ops   []project.Op `json:"ops"`
	}) (any, error) {
		return v.with(func(s *app.Session) (any, error) { return s.Store.Apply(you, in.Label, in.Ops) })
	})
	post(mux, "/api/undo", func(ctx context.Context, in struct {
		Task string `json:"task"`
		Redo bool   `json:"redo"`
	}) (any, error) {
		return v.with(func(s *app.Session) (any, error) {
			switch {
			case in.Task != "":
				return s.Store.UndoTask(in.Task, in.Redo)
			case in.Redo:
				return s.Store.Redo("you")
			}
			return s.Store.Undo("you")
		})
	})
	post(mux, "/api/sounds", func(ctx context.Context, in struct{}) (any, error) { return sfx.All, nil })
	mux.HandleFunc("GET /api/sound/{id}", func(w http.ResponseWriter, r *http.Request) {
		x := sfx.Find(r.PathValue("id"))
		if x == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(x.Make(0, 1)))
	})
	post(mux, "/api/smart", func(ctx context.Context, in struct {
		What, ID, Ref, Kind, Lang string
		At                        float64
	}) (any, error) {
		return v.with(func(s *app.Session) (any, error) {
			switch in.What {
			case "greenscreen":
				c, err := s.GreenScreen(ctx, you, in.ID)
				return map[string]string{"color": c}, err
			case "duck":
				n, err := s.Duck(ctx, you, in.ID, 0.25)
				return map[string]int{"count": n}, err
			case "match":
				return nil, s.MatchLook(ctx, you, in.ID, in.Ref)
			case "record":
				return nil, s.Record(in.At)
			case "record-stop":
				id, err := s.StopRecording(you)
				return map[string]string{"id": id}, err
			case "process":
				say := func(f float64, done bool) {
					v.Emit("process", map[string]any{"id": in.ID, "kind": in.Kind, "progress": f, "done": done})
				}
				last := time.Now()
				err := s.Process(ctx, you, in.ID, in.Kind, func(f float64) {
					if time.Since(last) > 200*time.Millisecond {
						last = time.Now()
						say(f, false)
					}
				})
				say(1, true)
				return nil, err
			case "sound":
				id, err := s.Sound(ctx, you, in.Kind, in.At, 0, nil)
				return map[string]string{"id": id}, err
			case "captions":
				say := func(f float64, done bool) {
					v.Emit("process", map[string]any{"id": "", "kind": "captions", "progress": f, "done": done})
				}
				n, err := s.Caption(ctx, you, in.Lang, func(f float64) { say(f, false) })
				say(1, true)
				return map[string]int{"count": n}, err
			case "beats":
				var b strings.Builder
				err := cli.Run(ctx, s, cli.Call{Args: []string{"beats", in.ID, "--markers", "4"}, Cwd: s.Dir}, &b)
				return map[string]string{"text": b.String()}, err
			}
			return nil, errors.New("unknown request")
		})
	})
	post(mux, "/api/import", func(ctx context.Context, in struct {
		Paths []string `json:"paths"`
	}) (any, error) {
		return v.with(func(s *app.Session) (any, error) {
			ids, bad, err := s.Import(ctx, you, in.Paths)
			return map[string]any{"ids": ids, "skipped": bad}, err
		})
	})
	post(mux, "/api/project/new", func(ctx context.Context, in struct {
		Dir, Name     string
		Width, Height int
		FPS           float64
	}) (any, error) {
		if in.Dir == "" || !filepath.IsAbs(in.Dir) {
			return nil, errors.New("choose a folder for the project")
		}
		if in.Width < 128 || in.Height < 128 || in.Width > 7680 || in.Height > 7680 || in.FPS < 10 || in.FPS > 120 {
			return nil, errors.New("that frame size or rate is not supported")
		}
		st, err := project.Create(in.Dir, in.Name, in.Width&^1, in.Height&^1, in.FPS)
		if err != nil {
			return nil, err
		}
		v.Use(st)
		return nil, nil
	})
	post(mux, "/api/project/sample", func(ctx context.Context, in struct{ Root string }) (any, error) {
		if in.Root == "" || !filepath.IsAbs(in.Root) {
			return nil, errors.New("choose a folder for the project")
		}
		st, err := app.Sample(ctx, in.Root)
		if err != nil {
			return nil, err
		}
		v.Use(st)
		return nil, nil
	})
	post(mux, "/api/tools/install", func(_ context.Context, in struct{ ID string }) (any, error) {
		// not tied to the request, so reloading the page does not cancel it
		err := tools.Install(v.ctx, in.ID, func(s tools.Status) { v.Emit("tool", s) })
		return map[string]any{"tools": tools.All(), "ffmpeg": render.HasFFmpeg()}, err
	})
	post(mux, "/api/agent/check", func(ctx context.Context, in struct{ Agent string }) (any, error) {
		return map[string]string{"state": app.SignedIn(ctx, in.Agent)}, nil
	})
	post(mux, "/api/browse", func(ctx context.Context, in struct{ Dir string }) (any, error) { return browse(in.Dir) })
	post(mux, "/api/project/open", func(ctx context.Context, in struct{ Dir string }) (any, error) { return nil, v.Open(in.Dir) })
	post(mux, "/api/project/close", func(ctx context.Context, in struct{}) (any, error) { v.Leave(); return nil, nil })
	post(mux, "/api/ask", func(ctx context.Context, in struct {
		Agent  string    `json:"agent"`
		Prompt string    `json:"prompt"`
		Scope  app.Scope `json:"scope"`
		Parent string    `json:"parent"`
	}) (any, error) {
		return v.with(func(s *app.Session) (any, error) { return s.Ask(in.Agent, in.Prompt, in.Scope, in.Parent) })
	})
	post(mux, "/api/tasks/stop", func(ctx context.Context, in struct{ ID string }) (any, error) {
		return v.with(func(s *app.Session) (any, error) { s.StopTask(in.ID); return nil, nil })
	})
	post(mux, "/api/export", func(ctx context.Context, in struct {
		Preset, Out, Encoder string
		From, To             float64
	}) (any, error) {
		return v.with(func(s *app.Session) (any, error) {
			e, err := s.StartExport(render.Job{Preset: in.Preset, Out: in.Out, Encoder: in.Encoder, From: in.From, To: in.To})
			if err != nil {
				return nil, err
			}
			return s.Export(e), nil
		})
	})
	post(mux, "/api/export/stop", func(ctx context.Context, in struct{ ID string }) (any, error) {
		return v.with(func(s *app.Session) (any, error) { s.CancelExport(in.ID); return nil, nil })
	})
	post(mux, "/api/settings", func(ctx context.Context, in app.Settings) (any, error) {
		s, err := app.UpdateSettings(func(s *app.Settings) { r := s.Recents; *s = in; s.Recents = r })
		return map[string]any{"settings": s, "agents": app.Agents()}, err
	})
	post(mux, "/api/native", func(ctx context.Context, in struct{ What, Name string }) (any, error) {
		if v.Native == nil {
			return nil, errors.New("not available in the browser")
		}
		switch in.What {
		case "files":
			f, err := v.Native.OpenFiles()
			return map[string]any{"paths": f}, err
		case "lut":
			f, err := v.Native.OpenFile("Choose a .cube LUT", "*.cube")
			return map[string]any{"path": f}, err
		case "svg":
			f, err := v.Native.OpenFile("Choose an SVG", "*.svg")
			if err != nil || f == "" {
				return map[string]any{"svg": ""}, err
			}
			b, err := os.ReadFile(f)
			return map[string]any{"svg": string(b), "path": f}, err
		case "folder":
			f, err := v.Native.OpenFolder(in.Name)
			return map[string]any{"path": f}, err
		case "save":
			return v.with(func(s *app.Session) (any, error) {
				d := filepath.Join(s.Dir, "exports")
				_ = os.MkdirAll(d, 0o755)
				f, err := v.Native.SaveFile(in.Name, d)
				return map[string]any{"path": f}, err
			})
		}
		return nil, errors.New("unknown request")
	})
	post(mux, "/api/default-export", func(ctx context.Context, in struct{ Ext string }) (any, error) {
		return v.with(func(s *app.Session) (any, error) {
			return map[string]string{"path": s.DefaultExport(filepath.Base(in.Ext))}, nil
		})
	})
	return mux
}

func (v *Server) Open(dir string) error {
	st, err := project.Open(dir)
	if err != nil {
		return err
	}
	if s := v.Session(); s != nil && s.Dir == st.Dir {
		return nil
	}
	if _, _, _, ok := Find(st.Dir); ok {
		return errors.New("this project is already open in another Offcut window")
	}
	v.Use(st)
	return nil
}

func (v *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", 500)
		return
	}
	c := make(chan []byte, 1024)
	v.mu.Lock()
	v.subs[c] = true
	v.mu.Unlock()
	defer func() {
		v.mu.Lock()
		delete(v.subs, c)
		v.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fmt.Fprint(w, "data: {\"type\":\"hello\"}\n\n")
	fl.Flush()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case b, ok := <-c:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", b)
		case <-tick.C:
			fmt.Fprint(w, ": still here\n\n")
		case <-r.Context().Done():
			return
		}
		fl.Flush()
	}
}

func (v *Server) media(w http.ResponseWriter, r *http.Request) {
	s := v.Session()
	if s == nil {
		http.Error(w, "no project", 404)
		return
	}
	p, _ := s.Store.Get()
	m := p.FindMedia(r.PathValue("id"))
	if m == nil {
		http.Error(w, "no such media", 404)
		return
	}
	f := ""
	switch r.PathValue("what") {
	case "source":
		f = m.Path
	case "proxy":
		f = media.File(m, map[string]string{"video": "proxy.mp4", "audio": "proxy.m4a", "image": "proxy.png"}[m.Kind])
	case "strip":
		f = media.File(m, "strip.jpg")
	case "peaks":
		f = media.File(m, "peaks.bin")
	case "still":
		t, err := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
		if err != nil || !(t >= 0) || m.Kind != "video" {
			http.Error(w, "bad time", 400)
			return
		}
		b, err := media.Still(r.Context(), m, t)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "max-age=3600") // the address holds the file's key and the time
		_, _ = w.Write(b)
		return
	default:
		http.Error(w, "not found", 404)
		return
	}
	http.ServeFile(w, r, f) // handles the range requests video needs
}

func (v *Server) frame(w http.ResponseWriter, r *http.Request) {
	s := v.Session()
	if s == nil {
		http.Error(w, "no project", 404)
		return
	}
	t, _ := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
	p, _ := s.Store.Get()
	f, err := os.CreateTemp("", "offcut-*.jpg")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	f.Close()
	defer os.Remove(f.Name())
	if err := render.Frame(r.Context(), p, t, 540, f.Name()); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, f.Name())
}

type lineWriter struct {
	mu sync.Mutex
	w  http.ResponseWriter
}

func (l *lineWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	j, _ := json.Marshal(map[string]string{"out": string(b)})
	_, err := l.w.Write(append(j, '\n'))
	if f, ok := l.w.(http.Flusher); ok {
		f.Flush()
	}
	return len(b), err
}

// cli runs a forwarded command and streams its output back.
func (v *Server) cli(w http.ResponseWriter, r *http.Request) {
	var c cli.Call
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&c); err != nil {
		reply(w, nil, err)
		return
	}
	s := v.Session()
	if s == nil {
		reply(w, nil, errNone)
		return
	}
	err := cli.Run(r.Context(), s, c, &lineWriter{w: w})
	end := map[string]any{"code": 0}
	if err != nil {
		end = map[string]any{"code": 1, "error": err.Error()}
	}
	b, _ := json.Marshal(end)
	_, _ = w.Write(append(b, '\n'))
}
