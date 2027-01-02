package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const FileName = "project.offcut"

// Actor says who made an edit. Task is the agent task it belongs to, if any.
type Actor struct {
	Name string `json:"name"` // "you", "claude", "codex", "cli"
	Task string `json:"task,omitempty"`
}

type change struct {
	kind, id      string
	before, after map[string]any // nil = did not exist
}

// Entry is one undoable step.
type Entry struct {
	ID      int       `json:"id"`
	Actor   Actor     `json:"actor"`
	Label   string    `json:"label"`
	Time    time.Time `json:"time"`
	Undone  bool      `json:"undone"`
	Rev     int       `json:"rev"`
	Clips   []string  `json:"clips,omitempty"`
	changes []change
}

type Update struct {
	Rev     int      `json:"rev"`
	Project *Project `json:"project"`
	History []*Entry `json:"history"`
}

type Store struct {
	mu       sync.Mutex
	saveMu   sync.Mutex
	p        *Project
	rev      int
	savedRev int
	hist     []*Entry
	nextE    int
	Dir      string
	OnUpdate func(Update)
	OnSave   func(error) // called when saving starts to fail, and when it works again
	saveErr  error
	backed   bool // guarded by saveMu
	timer    *time.Timer
	closed   bool
}

func Create(dir, name string, w, h int, fps float64) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, ".offcut"), 0o755); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err == nil {
		return nil, fmt.Errorf("%s already holds a project", dir)
	}
	s := &Store{p: New(name, w, h, fps), Dir: dir, rev: 1}
	return s, s.Save()
}

func Open(dir string) (*Store, error) {
	if filepath.Base(dir) == FileName {
		dir = filepath.Dir(dir)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no project in %s", dir)
		}
		return nil, err
	}
	var p Project
	if err := json.Unmarshal(b, &p); err != nil {
		old, e := os.ReadFile(filepath.Join(dir, ".offcut", "project.bak"))
		p = Project{}
		if e != nil || json.Unmarshal(old, &p) != nil {
			return nil, fmt.Errorf("%s is damaged: %w", FileName, err)
		}
		// keep the damaged file beside the project in case something in it is wanted
		_ = os.WriteFile(filepath.Join(dir, "damaged-"+FileName), b, 0o644)
	}
	p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool { return t == nil })
	p.Media = slices.DeleteFunc(p.Media, func(m *Media) bool { return m == nil })
	for _, t := range p.Tracks {
		t.Clips = slices.DeleteFunc(t.Clips, func(c *Clip) bool { return c == nil })
	}
	if p.Version != 1 {
		return nil, fmt.Errorf("this project was made by a newer version of Offcut")
	}
	for _, m := range p.Media { // paths inside the project folder are stored relative
		if !filepath.IsAbs(m.Path) {
			m.Path = filepath.Join(dir, m.Path)
		}
	}
	if p.Media == nil {
		p.Media = []*Media{}
	}
	if p.Markers == nil {
		p.Markers = []Marker{}
	}
	for _, t := range p.Tracks {
		if t.Clips == nil {
			t.Clips = []*Clip{}
		}
		for _, c := range t.Clips {
			c.normalise()
			if c.Graphic != nil && CheckSVG != nil { // a project from someone else must not smuggle in scripts
				if err := CheckSVG(c.Graphic.SVG, c.Graphic.Values); err != nil {
					return nil, fmt.Errorf("the graphic %q in this project is not safe to open: %w", c.Name, err)
				}
			}
		}
	}
	if err := p.Check(); err != nil {
		return nil, err
	}
	_ = os.MkdirAll(filepath.Join(dir, ".offcut"), 0o755)
	s := &Store{p: &p, Dir: dir, rev: 1, savedRev: 1}
	s.recall(b)
	return s, nil
}

// Save writes the project file in one step, so a crash never leaves half a file.
func (s *Store) Save() error { return s.save(false) }

// A save that was only planned is dropped once the project is closed: by then
// the files may belong to somebody who opened it again.
func (s *Store) save(planned bool) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	if planned && s.closed {
		s.mu.Unlock()
		return nil
	}
	q, rev, hist := s.p.Clone(), s.rev, s.past()
	s.mu.Unlock()
	for _, m := range q.Media {
		if r, err := filepath.Rel(s.Dir, m.Path); err == nil && !strings.HasPrefix(r, "..") {
			m.Path = r
		}
	}
	b, err := json.MarshalIndent(q, "", " ")
	if err == nil {
		tmp := filepath.Join(s.Dir, ".offcut", "project.tmp")
		file := filepath.Join(s.Dir, FileName)
		if err = writeSynced(tmp, b); err == nil {
			if !s.backed { // the edit as it was when it was opened
				if old, e := os.ReadFile(file); e == nil && json.Valid(old) {
					s.backed = os.WriteFile(filepath.Join(s.Dir, ".offcut", "project.bak"), old, 0o644) == nil
				}
			}
			if err = os.Rename(tmp, file); err == nil {
				s.remember(b, hist)
			}
		}
	}
	s.mu.Lock()
	changed := (s.saveErr == nil) != (err == nil)
	s.saveErr = err
	if err == nil {
		s.savedRev = rev
	}
	retry := err != nil && !s.closed
	if retry {
		s.timer = time.AfterFunc(5*time.Second, func() { _ = s.save(true) })
	}
	tell := s.OnSave
	s.mu.Unlock()
	if changed && tell != nil {
		tell(err)
	}
	return err
}

// past is the history in the form it is kept on disk.
func (s *Store) past() []pastEntry {
	h := s.hist[max(0, len(s.hist)-200):]
	out := make([]pastEntry, len(h))
	for i, e := range h {
		out[i].Entry = *e
		for _, c := range e.changes { // the maps are never changed once made
			out[i].Changes = append(out[i].Changes, pastChange{c.kind, c.id, c.before, c.after})
		}
	}
	return out
}

type pastChange struct {
	Kind   string         `json:"kind"`
	ID     string         `json:"id"`
	Before map[string]any `json:"before"`
	After  map[string]any `json:"after"`
}

type pastEntry struct {
	Entry
	Changes []pastChange `json:"changes"`
}

// past steps belong to one exact saved project in one place. With any other, undo would guess.
type pastFile struct {
	Of      string      `json:"of"`
	Dir     string      `json:"dir"`
	Entries []pastEntry `json:"entries"`
}

func (s *Store) historyFile() string { return filepath.Join(s.Dir, ".offcut", "history.json") }

func sumOf(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// remember keeps undo working after the project is closed. Failing only costs that.
func (s *Store) remember(saved []byte, h []pastEntry) {
	b, err := json.Marshal(pastFile{sumOf(saved), s.Dir, h})
	if err != nil {
		return
	}
	if tmp := s.historyFile() + ".tmp"; os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, s.historyFile())
	}
}

func (s *Store) recall(saved []byte) {
	b, err := os.ReadFile(s.historyFile())
	var f pastFile
	if err != nil || json.Unmarshal(b, &f) != nil || f.Of != sumOf(saved) || f.Dir != s.Dir {
		return
	}
	var hist []*Entry
	for i := range f.Entries {
		e := f.Entries[i].Entry
		for _, c := range f.Entries[i].Changes {
			for _, m := range []map[string]any{c.Before, c.After} {
				if g := decode[Clip](m).Graphic; c.Kind == "clip" && g != nil && CheckSVG != nil && CheckSVG(g.SVG, g.Values) != nil {
					return // the same rule as for the project itself
				}
			}
			e.changes = append(e.changes, change{c.Kind, c.ID, c.Before, c.After})
		}
		e.Rev = 0 // before anything that happens from now on
		s.nextE = max(s.nextE, e.ID)
		hist = append(hist, &e)
	}
	s.hist = hist
}

// writeSynced waits for the disk, so losing power cannot leave an empty project.
func writeSynced(p string, b []byte) error {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func (s *Store) SaveError() error { s.mu.Lock(); defer s.mu.Unlock(); return s.saveErr }

func (s *Store) Close() error {
	s.mu.Lock()
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
	}
	dirty := s.savedRev != s.rev
	s.mu.Unlock()
	if dirty {
		return s.Save()
	}
	return nil
}

func (s *Store) Get() (*Project, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p.Clone(), s.rev
}

func (s *Store) Snapshot() Update {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update()
}

func (s *Store) update() Update {
	h := s.hist
	if len(h) > 200 {
		h = h[len(h)-200:]
	}
	out := make([]*Entry, len(h))
	for i, e := range h {
		c := *e
		out[i] = &c
	}
	return Update{Rev: s.rev, Project: s.p.Clone(), History: out}
}

type Result struct {
	Rev     int        `json:"rev"`
	Created [][]string `json:"created"` // per op
	Label   string     `json:"label"`
}

// Apply runs ops as one undoable step: all of them, or none.
func (s *Store) Apply(who Actor, label string, ops []Op) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ops) == 0 {
		return Result{}, errors.New("no operations given")
	}
	q := s.p.Clone()
	res := Result{}
	var labels []string
	named := map[string]string{}
	for i := range ops {
		var ids []string
		var l string
		o := ops[i]
		err := o.named(named)
		if err == nil {
			ids, l, err = q.run(&o)
		}
		if err == nil && o.As != "" {
			if len(ids) == 0 {
				err = errf("there is nothing new to name %q", o.As)
			} else {
				named[o.As] = ids[0]
			}
		}
		if err != nil {
			if len(ops) > 1 {
				err = fmt.Errorf("operation %d (%s): %w. Nothing was changed", i+1, ops[i].Op, err)
			}
			return Result{}, err
		}
		if ids == nil {
			ids = []string{}
		}
		res.Created = append(res.Created, ids)
		if len(labels) == 0 || labels[len(labels)-1] != l {
			labels = append(labels, l)
		}
	}
	if err := q.Check(); err != nil {
		return Result{}, err
	}
	if label == "" {
		label = labels[0]
		if len(labels) > 1 {
			label = fmt.Sprintf("%s and %d more", labels[0], len(labels)-1)
		}
	}
	res.Label = label
	ch := diff(s.p, q)
	if len(ch) > 0 {
		if who.Name == "you" { // a new edit ends your redo chain
			s.hist = filter(s.hist, func(e *Entry) bool { return !(e.Undone && e.Actor.Name == "you") })
		}
		s.nextE++
		e := &Entry{ID: s.nextE, Actor: who, Label: label, Time: time.Now(), changes: ch}
		for _, c := range ch {
			if c.kind == "clip" && c.after != nil {
				e.Clips = append(e.Clips, c.id)
			}
		}
		s.hist = append(s.hist, e)
		s.commit(q)
		e.Rev = s.rev
	}
	res.Rev = s.rev
	return res, nil
}

func (s *Store) commit(q *Project) {
	s.p = q
	s.rev++
	if len(s.hist) > 1000 {
		s.hist = s.hist[len(s.hist)-1000:]
	}
	if s.OnUpdate != nil {
		s.OnUpdate(s.update())
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	if !s.closed {
		s.timer = time.AfterFunc(400*time.Millisecond, func() { _ = s.save(true) })
	}
}

func filter(h []*Entry, f func(*Entry) bool) []*Entry {
	var o []*Entry
	for _, e := range h {
		if f(e) {
			o = append(o, e)
		}
	}
	return o
}

// entities flattens a project so two versions can be compared piece by piece.
func entities(p *Project) map[[2]string]map[string]any {
	m := map[[2]string]map[string]any{}
	// numbers are float64 throughout, as they are in a history read back from disk
	m[[2]string{"project", ""}] = map[string]any{"name": p.Name, "width": float64(p.Width), "height": float64(p.Height), "fps": p.FPS}
	for i, x := range p.Media {
		e := toMap(x)
		e["_i"] = float64(i)
		m[[2]string{"media", x.ID}] = e
	}
	for i, t := range p.Tracks {
		m[[2]string{"track", t.ID}] = map[string]any{"id": t.ID, "kind": t.Kind, "name": t.Name, "muted": t.Muted, "hidden": t.Hidden, "locked": t.Locked, "_i": float64(i)}
		for _, c := range t.Clips {
			e := toMap(c)
			e["_track"] = t.ID
			m[[2]string{"clip", c.ID}] = e
		}
	}
	for _, k := range p.Markers {
		m[[2]string{"marker", k.ID}] = toMap(k)
	}
	return m
}

func diff(a, b *Project) []change {
	x, y := entities(a), entities(b)
	var out []change
	same := func(p, q map[string]any) bool {
		for k, v := range p {
			if k != "_i" && !reflect.DeepEqual(v, q[k]) {
				return false
			}
		}
		return len(p) == len(q)
	}
	for k, v := range x {
		w, ok := y[k]
		if !ok {
			out = append(out, change{k[0], k[1], v, nil})
		} else if !same(v, w) {
			out = append(out, change{k[0], k[1], v, w})
		}
	}
	for k, w := range y {
		if _, ok := x[k]; !ok {
			out = append(out, change{k[0], k[1], nil, w})
		}
	}
	order := map[string]int{"project": 0, "media": 1, "track": 2, "clip": 3, "marker": 4}
	sort.Slice(out, func(i, j int) bool {
		if out[i].kind != out[j].kind {
			return order[out[i].kind] < order[out[j].kind]
		}
		return out[i].id < out[j].id
	})
	return out
}

func decode[T any](m map[string]any) *T {
	n := map[string]any{}
	for k, v := range m {
		if !strings.HasPrefix(k, "_") {
			n[k] = v
		}
	}
	b, _ := json.Marshal(n)
	v := new(T)
	_ = json.Unmarshal(b, v)
	return v
}

// revert takes one entry's changes back out (or puts them back in when redo is
// set). Only fields nobody has touched since are changed, so undoing an agent's
// work never throws away edits you made alongside it.
func revert(p *Project, e *Entry, redo bool) (kept int) {
	cur := entities(p)
	type put struct {
		id  string
		ent map[string]any
	}
	var puts []put
	lift := map[string]bool{}
	for _, c := range e.changes {
		from, to := c.after, c.before
		if redo {
			from, to = c.before, c.after
		}
		now, exists := cur[[2]string{c.kind, c.id}]
		if (from == nil) == exists { // someone else removed or re-made it
			if to != nil || exists {
				kept++
			}
			continue
		}
		next := map[string]any{}
		if to == nil {
			next = nil
		} else if from == nil {
			for k, v := range to {
				next[k] = v
			}
		} else {
			missed := false
			for k, v := range now {
				next[k] = v
			}
			for k, v := range to {
				if reflect.DeepEqual(v, from[k]) {
					continue
				}
				if reflect.DeepEqual(now[k], from[k]) {
					next[k] = v
				} else {
					missed = true
				}
			}
			for k := range from {
				if _, ok := to[k]; !ok && reflect.DeepEqual(now[k], from[k]) {
					delete(next, k)
				}
			}
			if missed {
				kept++
			}
		}
		switch c.kind {
		case "project":
			q := decode[Project](next)
			p.Name, p.Width, p.Height, p.FPS = q.Name, q.Width, q.Height, q.FPS
		case "media":
			i := -1
			for j, m := range p.Media {
				if m.ID == c.id {
					i = j
				}
			}
			if next == nil {
				used := false
				for _, t := range p.Tracks {
					for _, k := range t.Clips {
						if k.MediaID == c.id {
							if used = true; e.touches(k.ID) {
								used = false
							}
						}
					}
				}
				if used {
					kept++
				} else if i >= 0 {
					p.Media = append(p.Media[:i:i], p.Media[i+1:]...)
				}
			} else if i >= 0 {
				p.Media[i] = decode[Media](next)
			} else {
				p.Media = append(p.Media, decode[Media](next))
			}
		case "track":
			t := p.FindTrack(c.id)
			if next == nil {
				free := true
				for _, k := range t.Clips {
					free = free && e.touches(k.ID)
				}
				if !free {
					kept++
					continue
				}
				defer func(id string) {
					for i, x := range p.Tracks {
						if x.ID == id && len(x.Clips) == 0 {
							p.Tracks = append(p.Tracks[:i:i], p.Tracks[i+1:]...)
							return
						}
					}
				}(c.id)
				continue
			}
			n := decode[Track](next)
			if t != nil {
				n.Clips = t.Clips
				*t = *n
			} else {
				n.Clips = []*Clip{}
				i := 0
				switch v := next["_i"].(type) {
				case int:
					i = v
				case float64:
					i = int(v)
				}
				i = min(i, len(p.Tracks))
				p.Tracks = append(p.Tracks[:i:i], append([]*Track{n}, p.Tracks[i:]...)...)
			}
		case "clip":
			lift[c.id] = true
			if next != nil {
				puts = append(puts, put{c.id, next})
			}
		case "marker":
			var ms = []Marker{}
			for _, m := range p.Markers {
				if m.ID != c.id {
					ms = append(ms, m)
				}
			}
			if next != nil {
				ms = append(ms, *decode[Marker](next))
			}
			sort.Slice(ms, func(i, j int) bool { return ms[i].Time < ms[j].Time })
			p.Markers = ms
		}
	}
	for _, t := range p.Tracks {
		ks := []*Clip{}
		for _, c := range t.Clips {
			if !lift[c.ID] {
				ks = append(ks, c)
			}
		}
		t.Clips = ks
	}
	for _, x := range puts {
		c := decode[Clip](x.ent)
		if c.Kind == "media" && p.FindMedia(c.MediaID) == nil {
			kept++
			continue
		}
		tid, _ := x.ent["_track"].(string)
		t := p.FindTrack(tid)
		if t == nil {
			kind := p.kindFor(c)
			for _, y := range p.Tracks {
				if y.Kind == kind {
					t = y
				}
			}
		}
		if t.busy(c.Start, c.End(), nil) != nil { // never overwrite newer work
			t = p.freeTrack(t, c.Start, c.End(), nil)
			kept++
		}
		t.Clips = append(t.Clips, c)
		t.sort()
	}
	return kept
}

func (e *Entry) touches(clip string) bool {
	for _, c := range e.changes {
		if c.kind == "clip" && c.id == clip {
			return true
		}
	}
	return false
}

type UndoResult struct {
	Label string `json:"label"`
	Kept  int    `json:"kept"` // things left alone because they changed since
	Count int    `json:"count"`
}

func (s *Store) step(sel []*Entry, redo bool) (UndoResult, error) {
	if len(sel) == 0 {
		if redo {
			return UndoResult{}, errors.New("nothing to redo")
		}
		return UndoResult{}, errors.New("nothing to undo")
	}
	q := s.p.Clone()
	r := UndoResult{Label: sel[0].Label, Count: len(sel)}
	for _, e := range sel {
		r.Kept += revert(q, e, redo)
	}
	if err := q.Check(); err != nil {
		return UndoResult{}, err
	}
	for _, e := range sel {
		e.Undone = !redo
	}
	s.commit(q)
	return r, nil
}

// Undo takes back the latest edit by name ("" means anyone).
func (s *Store) Undo(name string) (UndoResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.hist) - 1; i >= 0; i-- {
		if e := s.hist[i]; !e.Undone && (name == "" || e.Actor.Name == name) {
			return s.step([]*Entry{e}, false)
		}
	}
	return s.step(nil, false)
}

func (s *Store) Redo(name string) (UndoResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.hist { // oldest undone entry is the last one undone
		if e.Undone && e.Actor.Task == "" && (name == "" || e.Actor.Name == name) {
			return s.step([]*Entry{e}, true)
		}
	}
	return s.step(nil, true)
}

// UndoTask takes back (or re-applies) everything one agent task did.
func (s *Store) UndoTask(task string, redo bool) (UndoResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sel []*Entry
	for _, e := range s.hist {
		if e.Actor.Task == task && e.Undone == redo {
			if redo {
				sel = append(sel, e)
			} else {
				sel = append([]*Entry{e}, sel...)
			}
		}
	}
	return s.step(sel, redo)
}

// Since lists what others changed after rev, for telling an agent about edits
// made while it was working.
func (s *Store) Since(rev int, notTask string) []*Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Entry
	for _, e := range s.hist {
		if e.Rev > rev && !e.Undone && e.Actor.Task != notTask {
			c := *e
			out = append(out, &c)
		}
	}
	return out
}
