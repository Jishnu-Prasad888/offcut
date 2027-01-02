// Package app ties one open project together: edits, prepared media, agent
// tasks and exports. The window, the browser view and the CLI all share it.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"offcut/internal/fonts"
	"offcut/internal/graphic"
	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/render"
)

func init() {
	project.FontExists, project.Template, project.CheckSVG = fonts.Exists, graphic.Find, graphic.Check
	project.Footage = graphic.Footage
	project.CheckLUT = func(p string) error { _, _, err := media.ReadLUT(p); return err }
}

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type Session struct {
	Store *project.Store
	Prep  *media.Prep // nil in one-off CLI runs
	Dir   string

	URL, Token string // where agents reach this session

	mu      sync.Mutex
	emit    func(Event)
	tasks   []*Task
	running map[string]context.CancelFunc
	seen    map[string]int // last revision each agent task has seen
	exports []*Export
	nextID  int
	rec     *recording
	ctx     context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup
}

func Start(store *project.Store, emit func(Event), live bool) *Session {
	ctx, stop := context.WithCancel(context.Background())
	s := &Session{Store: store, Dir: store.Dir, emit: emit, running: map[string]context.CancelFunc{}, seen: map[string]int{}, ctx: ctx, stop: stop}
	if s.emit == nil {
		s.emit = func(Event) {}
	}
	s.loadTasks()
	if live {
		s.Prep = media.NewPrep(func(a media.Assets) { s.emit(Event{"assets", a}) })
		p, _ := store.Get()
		used := map[string]bool{}
		for _, t := range p.Tracks {
			for _, c := range t.Clips {
				used[c.MediaID] = true
			}
		}
		for _, first := range []bool{true, false} { // what is in the edit is needed first
			for _, m := range p.Media {
				if used[m.ID] == first {
					s.Prep.Add(m)
				}
			}
		}
		store.OnUpdate = func(u project.Update) {
			s.emit(Event{"project", u})
			for _, m := range u.Project.Media {
				s.Prep.Add(m)
			}
		}
		store.OnSave = func(err error) { // tell the user while they can still do something about it
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			s.emit(Event{"saved", map[string]string{"error": msg}})
		}
		remember(store.Dir)
	}
	writeAgentNotes(store.Dir)
	return s
}

func mkdirFor(f string) error { return os.MkdirAll(filepath.Dir(f), 0o755) }

func (s *Session) Close() error {
	s.mu.Lock()
	recording := s.rec != nil
	s.mu.Unlock()
	if recording {
		_, _ = s.StopRecording(project.Actor{Name: "you"})
	}
	s.stop()
	s.wg.Wait()
	if s.Prep != nil {
		s.Prep.Close()
	}
	return s.Store.Close()
}

func (s *Session) id(p string) string {
	s.nextID++
	return fmt.Sprintf("%s%d-%d", p, time.Now().Unix()%1e6, s.nextID)
}

// Import probes files and adds them to the project as one step. Folders are
// read one level deep.
func (s *Session) Import(ctx context.Context, who project.Actor, paths []string) ([]string, []string, error) {
	var files []string
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			es, _ := os.ReadDir(p)
			for _, e := range es {
				if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					files = append(files, filepath.Join(p, e.Name()))
				}
			}
		} else {
			files = append(files, p)
		}
	}
	var ops []project.Op
	problems := []string{}
	for _, f := range files {
		m, err := media.Probe(ctx, f)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		ops = append(ops, project.Op{Op: "media.add", NewMedia: m})
	}
	if len(ops) == 0 {
		if len(problems) > 0 {
			return nil, nil, errors.New(strings.Join(problems, "; "))
		}
		return nil, nil, errors.New("no files to import")
	}
	label := ""
	if len(ops) > 1 {
		label = fmt.Sprintf("Import %d files", len(ops))
	}
	r, err := s.Store.Apply(who, label, ops)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	for _, c := range r.Created {
		ids = append(ids, c...)
	}
	return ids, problems, nil
}

type Export struct {
	ID       string        `json:"id"`
	Out      string        `json:"out"`
	Preset   string        `json:"preset"`
	Status   string        `json:"status"` // running, done, failed, stopped
	Step     string        `json:"step"`
	Progress float64       `json:"progress"`
	Error    string        `json:"error,omitempty"`
	Stats    *render.Stats `json:"stats,omitempty"`
	cancel   context.CancelFunc
	done     chan struct{}
}

func (s *Session) StartExport(j render.Job) (*Export, error) {
	p, _ := s.Store.Get()
	pr, ok := render.FindPreset(j.Preset)
	if !ok {
		return nil, fmt.Errorf("no export preset %q", j.Preset)
	}
	if j.Out == "" {
		j.Out = s.freeName(pr.Ext)
	}
	if !filepath.IsAbs(j.Out) {
		j.Out = filepath.Join(s.Dir, j.Out)
	}
	if e := strings.TrimPrefix(strings.ToLower(filepath.Ext(j.Out)), "."); e != pr.Ext {
		if e == "" {
			j.Out += "." + pr.Ext
		} else {
			return nil, fmt.Errorf("%s makes a .%s file, but the name ends in .%s", pr.Name, pr.Ext, e)
		}
	}
	j.CacheIn = s.Dir
	ctx, cancel := context.WithCancel(s.ctx)
	s.mu.Lock()
	for _, x := range s.exports {
		if x.Status == "running" && x.Out == j.Out {
			s.mu.Unlock()
			cancel()
			return nil, fmt.Errorf("%s is already being exported", filepath.Base(j.Out))
		}
	}
	e := &Export{ID: s.id("x"), Out: j.Out, Preset: j.Preset, Status: "running", Step: "Starting", cancel: cancel, done: make(chan struct{})}
	s.exports = append(s.exports, e)
	s.mu.Unlock()
	s.wg.Add(1)
	last := time.Time{}
	push := func(f func()) {
		s.mu.Lock()
		f()
		c := *e
		s.mu.Unlock()
		s.emit(Event{"export", c})
	}
	push(func() {})
	go func() {
		defer s.wg.Done()
		defer close(e.done)
		defer cancel()
		st, err := safeExport(ctx, p, j, func(f float64, step string) {
			if time.Since(last) > 120*time.Millisecond {
				last = time.Now()
				push(func() { e.Progress, e.Step = f, step })
			}
		})
		push(func() {
			switch {
			case ctx.Err() != nil && err != nil:
				e.Status = "stopped"
			case err != nil:
				e.Status, e.Error = "failed", err.Error()
			default:
				e.Status, e.Progress, e.Stats = "done", 1, &st
			}
		})
	}()
	return e, nil
}

// safeExport turns a fault while rendering into a failed export, not a closed app.
func safeExport(ctx context.Context, p *project.Project, j render.Job, on func(float64, string)) (st render.Stats, err error) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "offcut: export failed: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("something went wrong inside Offcut: %v", r)
		}
	}()
	return render.Export(ctx, p, j, on)
}

// Export returns a copy of one export that is safe to read while it runs.
func (s *Session) Export(e *Export) Export { s.mu.Lock(); defer s.mu.Unlock(); return *e }

// WaitExport blocks until an export ends and reports progress on the way.
func (s *Session) WaitExport(ctx context.Context, e *Export, on func(Export)) (Export, error) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-e.done:
			s.mu.Lock()
			c := *e
			s.mu.Unlock()
			if c.Status != "done" {
				if c.Error == "" {
					c.Error = "the export was stopped"
				}
				return c, errors.New(c.Error)
			}
			return c, nil
		case <-ctx.Done():
			e.cancel()
			<-e.done
			return Export{}, ctx.Err()
		case <-t.C:
			s.mu.Lock()
			c := *e
			s.mu.Unlock()
			on(c)
		}
	}
}

func (s *Session) CancelExport(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.exports {
		if e.ID == id {
			e.cancel()
		}
	}
}

func (s *Session) Exports() []Export {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := []Export{}
	for _, e := range s.exports {
		o = append(o, *e)
	}
	return o
}

func (s *Session) freeName(ext string) string {
	p, _ := s.Store.Get()
	base := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, p.Name)
	for i := 1; ; i++ {
		n := base
		if i > 1 {
			n = fmt.Sprintf("%s %d", base, i)
		}
		f := filepath.Join(s.Dir, "exports", n+"."+ext)
		if _, err := os.Stat(f); err != nil {
			return f
		}
	}
}

func (s *Session) DefaultExport(ext string) string { return s.freeName(ext) }
