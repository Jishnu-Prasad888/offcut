// Package cli implements the offcut command. The same code runs in two places:
// inside the app, when a project is open there (the command line just forwards
// its words), or on its own against the project file.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"offcut/internal/app"
	"offcut/internal/fonts"
	"offcut/internal/graphic"
	"offcut/internal/media"
	"offcut/internal/project"
	"offcut/internal/render"
	"offcut/internal/sfx"
)

type Call struct {
	Args  []string `json:"args"`
	Cwd   string   `json:"cwd"`
	Task  string   `json:"task"`
	Agent string   `json:"agent"`
	Stdin string   `json:"stdin"`
}

type run struct {
	ctx  context.Context
	s    *app.Session
	c    Call
	out  io.Writer
	who  project.Actor
	p    *project.Project
	pos  []string
	flag map[string]string
	kv   map[string]any
	raw  map[string]string // the same as typed
}

const Usage = `offcut: edit video from the command line, alone or alongside the app

  offcut                      open the app
  offcut <folder>             open a project in the app
  offcut new <folder> [--size 1920x1080] [--fps 30] [--name "..."]
  offcut serve [folder]       no window; prints a browser address
  offcut ask "make it snappier" [--agent claude|codex] [--clips c1,c2]
  offcut sample [folder]      make a small project to play with
  offcut setup                what is installed; add ffmpeg, captions or scenes to download it
  offcut guide                every editing command, written for agents and people

Editing commands work on the project open in the app, or on the project in the
current folder. Choose another with --project <folder>.
`

var bools = map[string]bool{"json": true, "insert": true, "overwrite": true, "free": true, "ripple": true, "all": true, "leave-gap": true, "task": true, "wait": true, "no-wait": true, "clear": true}

func Run(ctx context.Context, s *app.Session, c Call, out io.Writer) error {
	r := &run{ctx: ctx, s: s, c: c, out: out, flag: map[string]string{}, kv: map[string]any{}, raw: map[string]string{}, who: project.Actor{Name: "cli"}}
	if c.Agent != "" {
		r.who.Name = c.Agent
	}
	if c.Task != "" {
		r.who.Task = c.Task
	}
	r.p, _ = s.Store.Get()
	if len(c.Args) == 0 {
		return errors.New("no command given")
	}
	if slices.Contains(c.Args[1:], "--help") || slices.Contains(c.Args[1:], "-h") {
		h := helpFor(c.Args[0])
		if h == "" {
			return fmt.Errorf("unknown command %q. Run `offcut guide`", c.Args[0])
		}
		fmt.Fprint(out, h)
		return nil
	}
	if err := r.parse(c.Args[0], c.Args[1:]); err != nil {
		return err
	}
	err := r.do(c.Args[0])
	if n := s.News(c.Task); n != "" {
		fmt.Fprint(out, n)
	}
	return err
}

// helpFor finds a command's lines in the guide.
func helpFor(cmd string) string {
	var b strings.Builder
	for _, l := range strings.Split(app.Guide, "\n") {
		for _, part := range strings.Split(l, " | ") {
			if f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(part), "offcut ")); strings.HasPrefix(l, "    offcut ") && len(f) > 0 && f[0] == cmd {
				fmt.Fprintln(&b, strings.TrimSpace(l))
				break
			}
		}
	}
	return b.String()
}

var kvRe = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_]*(?:\.[a-zA-Z0-9]+)?)=((?s).*)$`)

func (r *run) parse(cmd string, args []string) error {
	takesKV := slices.Contains([]string{"set", "add", "text", "color", "track", "project", "graphic", "adjust", "effect", "sound", "ramp"}, cmd)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-o" {
			a = "--out-file"
		}
		if strings.HasPrefix(a, "--") {
			k, v, has := strings.Cut(a[2:], "=")
			if !has {
				if bools[k] {
					v = "true"
				} else if i+1 < len(args) {
					i++
					v = args[i]
				} else {
					return fmt.Errorf("--%s needs a value", k)
				}
			}
			r.flag[k] = v
			continue
		}
		if m := kvRe.FindStringSubmatch(a); m != nil && takesKV && !(cmd == "text" && len(r.pos) == 0) {
			r.kv[m[1]], r.raw[m[1]] = value(m[1], m[2]), m[2]
			continue
		}
		r.pos = append(r.pos, a)
	}
	return nil
}

func value(k, v string) any {
	switch k {
	case "text.content", "name", "note", "text.font", "fill", "text.color", "text.boxColor", "text.outlineColor", "key.color", "lut":
		return strings.ReplaceAll(v, `\n`, "\n")
	}
	if v == "true" || v == "false" {
		return v == "true"
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f
	}
	return v
}

func (r *run) time(s string) (float64, error) {
	switch {
	case s == "end":
		return r.p.Duration(), nil
	case strings.HasSuffix(s, "f"):
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "f"), 64)
		if err == nil {
			return n / r.p.FPS, nil
		}
	case strings.Contains(s, ":"):
		t := 0.0
		for _, x := range strings.Split(s, ":") {
			n, err := strconv.ParseFloat(x, 64)
			if err != nil {
				return 0, fmt.Errorf("%q is not a time", s)
			}
			t = t*60 + n
		}
		return t, nil
	default:
		if n, err := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64); err == nil {
			return n, nil
		}
	}
	return 0, fmt.Errorf("%q is not a time. Use seconds (12.5), m:ss (1:02.5), frames (90f) or end", s)
}

func (r *run) ftime(names ...string) (*float64, error) {
	for _, n := range names {
		if v, ok := r.flag[n]; ok {
			t, err := r.time(v)
			return &t, err
		}
	}
	return nil, nil
}

func (r *run) fnum(name string, def float64) (float64, error) {
	v, ok := r.flag[name]
	if !ok {
		return def, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, fmt.Errorf("--%s needs a number", name)
	}
	return f, nil
}

func (r *run) mode() string {
	for _, m := range []string{"insert", "overwrite", "free"} {
		if r.flag[m] == "true" {
			return m
		}
	}
	return ""
}

func (r *run) path(p string) string {
	if h, ok := strings.CutPrefix(p, "~/"); ok {
		if d, err := os.UserHomeDir(); err == nil {
			return filepath.Join(d, h)
		}
	}
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(r.c.Cwd, p)
}

func (r *run) shot(ext string) string {
	d := filepath.Join(r.s.Dir, ".offcut", "frames")
	_ = os.MkdirAll(d, 0o755)
	if es, err := os.ReadDir(d); err == nil && len(es) > 60 {
		for _, e := range es {
			if i, err := e.Info(); err == nil && time.Since(i.ModTime()) > time.Hour {
				_ = os.Remove(filepath.Join(d, e.Name()))
			}
		}
	}
	return filepath.Join(d, fmt.Sprintf("%d.%s", time.Now().UnixNano()/1e5, ext))
}

func (r *run) apply(ops ...project.Op) error {
	res, err := r.s.Store.Apply(r.who, "", ops)
	if err != nil {
		return err
	}
	var made []string
	names := map[string]string{}
	for i, c := range res.Created {
		made = append(made, c...)
		if len(c) > 0 && ops[i].As != "" {
			names[c[0]] = ops[i].As
		}
	}
	fmt.Fprintln(r.out, res.Label)
	p, _ := r.s.Store.Get()
	touched := append([]string{}, made...)
	for _, o := range ops {
		if o.ID != "" {
			touched = append(touched, o.ID)
		}
		touched = append(touched, o.IDs...)
	}
	slices.Sort(touched)
	for i, id := range slices.Compact(touched) {
		if i == 60 {
			fmt.Fprintf(r.out, "  and more\n")
			break
		}
		if t, c := p.FindClip(id); c != nil {
			as := ""
			if n := names[id]; n != "" {
				as = " " + n
			}
			fmt.Fprintf(r.out, "  %s%s on %s, %.2f to %.2f\n", id, as, t.ID, c.Start, c.End())
			if x := c.Text; x != nil {
				f := x.Font
				if x.Bold {
					f += "-bold"
				}
				for _, ln := range strings.Split(x.Content, "\n") {
					if w := fonts.Width(ln, f, x.Size) * c.Scale * math.Min(float64(p.Width), float64(p.Height)) / 1080 / float64(p.Width); w > 0.96 {
						fmt.Fprintf(r.out, "  Warning: %q is %.0f%% of the frame width. Break the line or lower text.size\n", ln, w*100)
					}
				}
			}
		} else if slices.Contains(made, id) {
			fmt.Fprintf(r.out, "  created %s\n", id)
		}
	}
	return nil
}

// graphic adds a template or a drawing, or changes one that is there.
func (r *run) graphic(T func(...string) *float64, ap func(...project.Op) error) error {
	what := r.pos[0]
	svg, kind := "", ""
	read := func(p string) error {
		if p == "-" {
			svg = r.c.Stdin
		} else {
			b, err := os.ReadFile(r.path(p))
			if err != nil {
				return err
			}
			svg = string(b)
		}
		if strings.TrimSpace(svg) == "" {
			return errors.New("the drawing is empty")
		}
		return nil
	}
	_, old := r.p.FindClip(what)
	switch {
	case old != nil:
		if old.Graphic == nil {
			return fmt.Errorf("%s is not a graphic", what)
		}
		if len(r.pos) > 1 {
			if err := read(r.pos[1]); err != nil {
				return err
			}
		}
	case what == "-" || strings.HasSuffix(strings.ToLower(what), ".svg") || strings.HasSuffix(strings.ToLower(what), ".js"):
		if err := read(what); err != nil {
			return err
		}
	default:
		if kind = what; graphic.Find(kind) == "" {
			return fmt.Errorf("no template %q. Run `offcut graphics`, or give an .svg file or - to read one", kind)
		}
	}
	src := svg
	if src == "" {
		if src = graphic.Find(kind); old != nil {
			src = old.Graphic.SVG
		}
	}
	vals, set := map[string]string{}, map[string]any{}
	names := []string{}
	for _, f := range graphic.Fields(src) {
		names = append(names, f.Name)
	}
	for k, v := range r.raw {
		if slices.Contains(names, k) {
			vals[k] = v
		} else {
			set[k] = r.kv[k]
		}
	}
	var err error
	if old != nil {
		ops := []project.Op{}
		if svg != "" || len(vals) > 0 {
			ops = append(ops, project.Op{Op: "graphic.set", ID: what, Text: svg, Values: vals})
		}
		if len(set) > 0 {
			ops = append(ops, project.Op{Op: "clip.set", ID: what, Set: set})
		}
		err = ap(ops...)
	} else {
		err = ap(project.Op{Op: "graphic.add", Text: svg, Kind: kind, Values: vals, Set: set, At: T("at"), Duration: T("for", "duration"), Track: r.flag["track"], Mode: r.mode()})
	}
	if err != nil && len(names) > 0 && strings.Contains(err.Error(), "unknown field") {
		return fmt.Errorf("%w. This graphic's fields are %s", err, strings.Join(names, ", "))
	}
	return err
}

func (r *run) beats() error {
	m := r.p.FindMedia(r.pos[0])
	_, c := r.p.FindClip(r.pos[0])
	if c != nil {
		m = r.p.FindMedia(c.MediaID)
	}
	if m == nil {
		return fmt.Errorf("no media or clip %q", r.pos[0])
	}
	b, err := media.FindBeats(r.ctx, m)
	if err != nil {
		return err
	}
	if c == nil {
		fmt.Fprintf(r.out, "%.1f beats a minute, source times: %.2f\n", b.BPM, b.Times)
		return nil
	}
	ts := []float64{}
	for _, t := range b.Times {
		if x := c.Start + (t-c.In)/c.Speed; x >= c.Start-1e-6 && x < c.End() {
			ts = append(ts, r.p.Snap(x))
		}
	}
	fmt.Fprintf(r.out, "%.1f beats a minute, on the timeline: %.2f\n", b.BPM*c.Speed, ts)
	if v := r.flag["markers"]; v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return errors.New("--markers needs a whole number, such as 4 for every fourth beat")
		}
		var ops []project.Op
		for i := 0; i < len(ts); i += n {
			ops = append(ops, project.Op{Op: "marker.add", At: &ts[i], Text: "Beat"})
		}
		if len(ops) == 0 {
			return errors.New("no beats inside this clip")
		}
		_, err = r.s.Store.Apply(r.who, fmt.Sprintf("Mark %d beats", len(ops)), ops)
		return err
	}
	return nil
}

func (r *run) need(n int, how string) error {
	if len(r.pos) < n {
		return fmt.Errorf("usage: offcut %s", how)
	}
	return nil
}

func (r *run) known(allowed ...string) error {
	for k := range r.flag {
		if !slices.Contains(allowed, k) && k != "project" && k != "json" {
			return fmt.Errorf("unknown option --%s", k)
		}
	}
	return nil
}

func (r *run) media(id string) (*project.Media, error) {
	if m := r.p.FindMedia(id); m != nil {
		return m, nil
	}
	return nil, fmt.Errorf("no media %q. Run `offcut media`", id)
}

func (r *run) print(v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	fmt.Fprintln(r.out, string(b))
	return err
}

func (r *run) spread(from, to float64, def int) ([]float64, error) {
	if v, ok := r.flag["at"]; ok {
		var ts []float64
		for _, x := range strings.Split(v, ",") {
			t, err := r.time(x)
			if err != nil {
				return nil, err
			}
			ts = append(ts, t)
		}
		return ts, nil
	}
	n, err := r.fnum("count", float64(def))
	if err != nil || n < 1 || n > 36 {
		return nil, errors.New("--count must be 1 to 36")
	}
	a, err := r.ftime("from")
	if err != nil {
		return nil, err
	}
	b, err := r.ftime("to")
	if err != nil {
		return nil, err
	}
	if a != nil {
		from = *a
	}
	if b != nil {
		to = *b
	}
	var ts []float64
	for i := 0.0; i < n; i++ {
		ts = append(ts, math.Round((from+(to-from)*(i+0.5)/n)*100)/100)
	}
	return ts, nil
}

func (r *run) do(cmd string) error {
	var known = map[string][]string{
		"timeline": {}, "clip": {}, "media": {}, "history": {}, "fonts": {}, "guide": {}, "batch": {}, "set": {}, "duplicate": {}, "detach": {}, "group": {}, "ungroup": {}, "track": {}, "marker": {}, "project": {}, "tasks": {}, "import": {},
		"frame": {"out-file", "size"}, "sheet": {"from", "to", "count", "at", "out-file"}, "look": {"from", "to", "count", "at", "out-file"},
		"silences": {"db", "min"}, "scenes": {"threshold"}, "transcribe": {"lang", "model"}, "remove-silence": {"db", "min", "pad"},
		"add": {"in", "out", "at", "track", "duration", "for", "insert", "overwrite", "free"}, "text": {"at", "for", "duration", "track", "insert", "overwrite", "free"}, "color": {"at", "for", "duration", "track", "insert", "overwrite", "free"},
		"slip": {"to", "by"}, "move": {"to", "by", "track", "ripple", "insert", "overwrite", "free"}, "trim": {"start", "end", "in", "out", "duration", "ripple", "overwrite"},
		"split": {"at", "all"}, "delete": {"ripple"}, "cut": {"tracks", "leave-gap"}, "speed": {"ripple"}, "ramp": {}, "sounds": {}, "sound": {"at", "for", "duration"}, "transition": {}, "gaps": {"track"}, "captions": {"at", "lang"},
		"graphic": {"at", "for", "duration", "track", "insert", "overwrite", "free"}, "graphics": {"code"}, "adjust": {"at", "for", "duration", "track", "insert", "overwrite", "free"}, "effect": {}, "effects": {}, "key": {"clear"},
		"greenscreen": {}, "freeze": {"at", "for"}, "beats": {"markers"}, "duck": {"to"}, "match": {}, "process": {},
		"undo": {"task"}, "redo": {}, "export": {"out-file", "preset", "from", "to", "encoder", "overwrite"}, "ask": {"agent", "clips", "from", "to", "at", "reply", "no-wait"},
	}
	al, ok := known[cmd]
	if !ok {
		return fmt.Errorf("unknown command %q. Run `offcut guide`", cmd)
	}
	if err := r.known(al...); err != nil {
		return err
	}
	if n, ok := map[string]int{"timeline": 0, "media": 0, "history": 0, "fonts": 0, "guide": 1, "tasks": 0, "graphics": 0, "effects": 0, "adjust": 0, "gaps": 0, "undo": 0, "redo": 0, "export": 0, "sheet": 0, "project": 0,
		"clip": 1, "frame": 1, "look": 1, "silences": 1, "scenes": 1, "transcribe": 1, "remove-silence": 1, "add": 1, "color": 1, "greenscreen": 1, "freeze": 1, "beats": 1, "duck": 1, "sound": 1, "sounds": 0, "batch": 1, "cut": 2, "match": 2, "process": 2, "graphic": 2}[cmd]; ok && len(r.pos) > n {
		return fmt.Errorf("%s does not take %q. %s", cmd, r.pos[n], strings.TrimSpace(helpFor(cmd)))
	}
	var terr error
	T := func(names ...string) *float64 {
		t, err := r.ftime(names...)
		if err != nil && terr == nil {
			terr = err
		}
		return t
	}
	ap := func(ops ...project.Op) error {
		if terr != nil {
			return terr
		}
		return r.apply(ops...)
	}
	ripple := r.flag["ripple"] == "true"

	switch cmd {
	case "guide":
		if len(r.pos) > 0 && strings.HasPrefix(r.pos[0], "scene") {
			fmt.Fprint(r.out, app.SceneGuide)
			return nil
		}
		fmt.Fprint(r.out, app.Guide)
		return nil
	case "timeline":
		if r.flag["json"] != "" {
			return r.print(r.p)
		}
		fmt.Fprint(r.out, app.Describe(r.p))
		return nil
	case "clip":
		if err := r.need(1, "clip <id>"); err != nil {
			return err
		}
		t, c := r.p.FindClip(r.pos[0])
		if c == nil {
			return fmt.Errorf("no clip %q", r.pos[0])
		}
		fmt.Fprintln(r.out, "track", t.ID)
		return r.print(c)
	case "media":
		if r.flag["json"] != "" {
			return r.print(r.p.Media)
		}
		if len(r.p.Media) == 0 {
			fmt.Fprintln(r.out, "No media yet. Run `offcut import <files>`")
		}
		fmt.Fprint(r.out, app.DescribeMedia(r.p))
		return nil
	case "fonts":
		for _, f := range fonts.All() {
			fmt.Fprintf(r.out, "%-10s %s\n", f.ID, f.Name)
		}
		return nil
	case "history":
		for _, e := range r.s.Store.Snapshot().History {
			u := ""
			if e.Undone {
				u = " (undone)"
			}
			fmt.Fprintf(r.out, "%s  %-7s %s%s\n", e.Time.Format("15:04:05"), e.Actor.Name, e.Label, u)
		}
		return nil
	case "tasks":
		for _, t := range r.s.Tasks() {
			fmt.Fprintf(r.out, "%s  %-7s %-8s %s\n", t.ID, t.Agent, t.Status, t.Prompt)
		}
		return nil

	case "frame":
		if err := r.need(1, "frame <time> [-o file.png]"); err != nil {
			return err
		}
		t, err := r.time(r.pos[0])
		if err != nil {
			return err
		}
		sz, err := r.fnum("size", 540)
		if err != nil {
			return err
		}
		out := r.shot("jpg")
		if o := r.flag["out-file"]; o != "" {
			if e := strings.ToLower(filepath.Ext(o)); e != ".jpg" && e != ".png" {
				return errors.New("pictures are saved as .jpg or .png")
			}
			out = r.path(o)
		}
		if err := render.Frame(r.ctx, r.p, t, int(sz), out); err != nil {
			return err
		}
		fmt.Fprintln(r.out, out)
		return nil
	case "sheet":
		if r.p.Duration() == 0 {
			return errors.New("the timeline is empty")
		}
		ts, err := r.spread(0, r.p.Duration(), 9)
		if err != nil {
			return err
		}
		out := r.shot("jpg")
		if o := r.flag["out-file"]; o != "" {
			if e := strings.ToLower(filepath.Ext(o)); e != ".jpg" && e != ".png" {
				return errors.New("pictures are saved as .jpg or .png")
			}
			out = r.path(o)
		}
		if err := render.Sheet(r.ctx, r.p, ts, out); err != nil {
			return err
		}
		fmt.Fprintf(r.out, "%s\nTimes: %v\n", out, ts)
		return nil
	case "look":
		if err := r.need(1, "look <media>"); err != nil {
			return err
		}
		m, err := r.media(r.pos[0])
		if err != nil {
			return err
		}
		if m.Kind == "audio" {
			return fmt.Errorf("%s is only sound", m.Name)
		}
		ts, err := r.spread(0, m.Duration, 9)
		if err != nil {
			return err
		}
		if m.Kind == "image" {
			ts = []float64{0}
		}
		out := r.shot("jpg")
		if o := r.flag["out-file"]; o != "" {
			if e := strings.ToLower(filepath.Ext(o)); e != ".jpg" && e != ".png" {
				return errors.New("pictures are saved as .jpg or .png")
			}
			out = r.path(o)
		}
		if err := render.SourceSheet(r.ctx, m, ts, out); err != nil {
			return err
		}
		fmt.Fprintf(r.out, "%s\nSource times: %v\n", out, ts)
		return nil
	case "silences", "scenes", "transcribe":
		if err := r.need(1, cmd+" <media>"); err != nil {
			return err
		}
		m, err := r.media(r.pos[0])
		if err != nil {
			return err
		}
		if cmd == "scenes" {
			th, err := r.fnum("threshold", 0.3)
			if err != nil {
				return err
			}
			x, err := media.Scenes(r.ctx, m, th)
			if err != nil {
				return err
			}
			fmt.Fprintf(r.out, "%d cuts: %.2f\n", len(x), x)
			return nil
		}
		if cmd == "transcribe" {
			w, err := media.Transcribe(r.ctx, m, r.flag["model"], r.flag["lang"])
			if err != nil {
				return err
			}
			if r.flag["json"] != "" {
				return r.print(w)
			}
			for _, x := range w {
				fmt.Fprintf(r.out, "%7.2f %7.2f  %s\n", x.From, x.To, x.Text)
			}
			return nil
		}
		rs, err := r.silent(m)
		if err != nil {
			return err
		}
		for _, x := range rs {
			fmt.Fprintf(r.out, "%.2f to %.2f  (%.2fs)\n", x.From, x.To, x.To-x.From)
		}
		if len(rs) == 0 {
			fmt.Fprintln(r.out, "No silence found")
		}
		return nil

	case "import":
		if err := r.need(1, "import <files...>"); err != nil {
			return err
		}
		var ps []string
		for _, p := range r.pos {
			ps = append(ps, r.path(p))
		}
		ids, bad, err := r.s.Import(r.ctx, r.who, ps)
		if err != nil {
			return err
		}
		r.p, _ = r.s.Store.Get()
		for _, id := range ids {
			m := r.p.FindMedia(id)
			fmt.Fprintf(r.out, "%s  %s  %s\n", m.ID, m.Name, m.Kind)
		}
		for _, b := range bad {
			fmt.Fprintln(r.out, "Skipped:", b)
		}
		return nil
	case "add":
		if err := r.need(1, "add <media> [--in t --out t] [--at t] [--track V1]"); err != nil {
			return err
		}
		return ap(project.Op{Op: "clip.add", Media: r.pos[0], In: T("in"), Out: T("out"), At: T("at"), Duration: T("duration", "for"), Track: r.flag["track"], Mode: r.mode(), Set: r.kv})
	case "text":
		if err := r.need(1, `text "Words" [--at t] [--for t]`); err != nil {
			return err
		}
		return ap(project.Op{Op: "text.add", Text: strings.ReplaceAll(strings.Join(r.pos, " "), `\n`, "\n"), At: T("at"), Duration: T("for", "duration"), Track: r.flag["track"], Mode: r.mode(), Set: r.kv})
	case "graphics":
		if id := r.flag["code"]; id != "" {
			if graphic.Find(id) == "" {
				return fmt.Errorf("no template %q", id)
			}
			fmt.Fprintln(r.out, graphic.Find(id))
			return nil
		}
		for _, t := range graphic.Templates() {
			var f []string
			for _, x := range t.Fields {
				f = append(f, fmt.Sprintf("%s=%q", x.Name, strings.Replace(strings.Replace(x.Default, graphic.Small, "media:", 1), "media:", "m1@0", 1)))
			}
			fmt.Fprintf(r.out, "%-12s %s\n             %s\n", t.ID, t.About, strings.Join(f, " "))
		}
		return nil
	case "graphic":
		if err := r.need(1, "graphic <template | file.svg | -> [--at t] [--for t] [field=value...]"); err != nil {
			return err
		}
		return r.graphic(T, ap)
	case "adjust":
		return ap(project.Op{Op: "adjust.add", At: T("at"), Duration: T("for", "duration"), Track: r.flag["track"], Mode: r.mode(), Set: r.kv})
	case "effects":
		fmt.Fprintln(r.out, strings.Join(project.Effects, " "))
		return nil
	case "effect":
		if err := r.need(3, "effect <ids...> add|set|remove <type|all> [amount=0.5] [color=#rrggbb]"); err != nil {
			return err
		}
		n := len(r.pos)
		verb, kind := r.pos[n-2], r.pos[n-1]
		if !slices.Contains([]string{"add", "set", "remove"}, verb) {
			return errors.New("usage: offcut effect <ids...> add|set|remove <type|all> [amount=0.5]")
		}
		return ap(project.Op{Op: "effect." + verb, IDs: r.pos[:n-2], Kind: kind, Set: r.kv, All: kind == "all"})
	case "key":
		if err := r.need(2, "key <id> <property> <time>=<value>[:ease] ... | --clear"); err != nil {
			return err
		}
		o := project.Op{Op: "keys.set", ID: r.pos[0], Kind: r.pos[1]}
		for _, a := range r.pos[2:] {
			t, v, ok := strings.Cut(a, "=")
			v, ease, _ := strings.Cut(v, ":")
			f, err := strconv.ParseFloat(v, 64)
			if !ok || err != nil {
				return fmt.Errorf("%q should look like 1.5=0.8 or 1.5=0.8:out", a)
			}
			at, err := r.time(t)
			if err != nil {
				return err
			}
			o.Keys = append(o.Keys, project.Key{T: at, V: f, Ease: ease})
		}
		if len(o.Keys) == 0 && r.flag["clear"] == "" {
			return errors.New("give at least one time=value, or --clear")
		}
		return ap(o)
	case "greenscreen":
		if err := r.need(1, "greenscreen <id>"); err != nil {
			return err
		}
		c, err := r.s.GreenScreen(r.ctx, r.who, r.pos[0])
		if err == nil {
			fmt.Fprintf(r.out, "Removed %s. Look at a frame, then tune key.similarity, key.smooth and key.spill if needed\n", c)
		}
		return err
	case "freeze":
		if err := r.need(1, "freeze <id> --at t [--for 2]"); err != nil {
			return err
		}
		return ap(project.Op{Op: "clip.freeze", ID: r.pos[0], At: T("at"), Duration: T("for")})
	case "beats":
		if err := r.need(1, "beats <media or clip> [--markers 4]"); err != nil {
			return err
		}
		return r.beats()
	case "duck":
		if err := r.need(1, "duck <music clip> [--to 0.25]"); err != nil {
			return err
		}
		to, err := r.fnum("to", 0.25)
		if err != nil || to < 0 || to > 1 {
			return errors.New("--to must be 0 to 1")
		}
		n, err := r.s.Duck(r.ctx, r.who, r.pos[0], to)
		if err == nil {
			fmt.Fprintf(r.out, "Lowered in %d %s, as volume keyframes\n", n, map[bool]string{true: "place", false: "places"}[n == 1])
		}
		return err
	case "match":
		if err := r.need(2, "match <id> <reference id>"); err != nil {
			return err
		}
		if err := r.s.MatchLook(r.ctx, r.who, r.pos[0], r.pos[1]); err != nil {
			return err
		}
		fmt.Fprintln(r.out, "Matched. Compare frames of both, then fine tune")
		return nil
	case "process":
		if err := r.need(2, "process <id> stabilize|smooth-slow|denoise-video|upscale"); err != nil {
			return err
		}
		last := -1
		err := r.s.Process(r.ctx, r.who, r.pos[0], r.pos[1], func(f float64) {
			if n := int(f * 4); n != last {
				last = n
				fmt.Fprintf(r.out, "%.0f%%\n", f*100)
			}
		})
		if err == nil {
			fmt.Fprintln(r.out, "Done")
		}
		return err
	case "color":
		if err := r.need(1, `color "#101010" [--at t] [--for t]`); err != nil {
			return err
		}
		r.kv["fill"] = r.pos[0]
		return ap(project.Op{Op: "color.add", At: T("at"), Duration: T("for", "duration"), Track: r.flag["track"], Mode: r.mode(), Set: r.kv})
	case "set":
		if err := r.need(1, "set <ids...> key=value..."); err != nil {
			return err
		}
		if len(r.kv) == 0 {
			return errors.New("nothing to set. Use key=value, such as volume=0.5")
		}
		if r.p.FindMedia(r.pos[0]) != nil && len(r.pos) == 1 {
			return ap(project.Op{Op: "media.set", ID: r.pos[0], Set: r.kv})
		}
		return ap(project.Op{Op: "clip.set", IDs: r.pos, Set: r.kv})
	case "move":
		if err := r.need(1, "move <ids...> --to t"); err != nil {
			return err
		}
		o := project.Op{Op: "clip.move", IDs: r.pos, At: T("to"), Delta: T("by"), Track: r.flag["track"], Mode: r.mode(), Ripple: ripple}
		if o.At == nil && o.Delta == nil && o.Track == "" {
			return errors.New("say where: --to, --by or --track")
		}
		return ap(o)
	case "trim":
		if err := r.need(1, "trim <id> [--start t] [--end t] [--in t] [--out t]"); err != nil {
			return err
		}
		end, long := T("end"), T("duration")
		if err := ap(project.Op{Op: "clip.trim", ID: r.pos[0], IDs: r.pos[1:], From: T("start"), To: end, In: T("in"), Out: T("out"), Duration: long, Ripple: ripple, Mode: r.mode()}); err != nil {
			return err
		}
		p, _ := r.s.Store.Get()
		if _, c := p.FindClip(r.pos[0]); c != nil && (end != nil && c.End() < *end-2*p.Frame() || long != nil && c.Duration < *long-2*p.Frame()) {
			fmt.Fprintln(r.out, "  It is shorter than you asked, because the recording ends there. Slow it down or start it from an earlier moment to fill the time")
		}
		return nil
	case "slip":
		if err := r.need(1, "slip <ids...> --to <source time> | --by t"); err != nil {
			return err
		}
		return ap(project.Op{Op: "clip.slip", IDs: r.pos, At: T("to"), Delta: T("by")})
	case "split":
		return ap(project.Op{Op: "clip.split", IDs: r.pos, At: T("at"), All: r.flag["all"] == "true"})
	case "delete":
		var ops []project.Op
		var clips []string
		for _, id := range r.pos {
			switch {
			case strings.HasPrefix(id, "m"):
				ops = append(ops, project.Op{Op: "media.remove", ID: id})
			case strings.HasPrefix(id, "k"):
				ops = append(ops, project.Op{Op: "marker.remove", ID: id})
			default:
				clips = append(clips, id)
			}
		}
		if len(clips) > 0 || len(ops) == 0 {
			ops = append(ops, project.Op{Op: "clip.delete", IDs: clips, Ripple: ripple})
		}
		return ap(ops...)
	case "cut":
		if err := r.need(2, "cut <from> <to>"); err != nil {
			return err
		}
		a, err := r.time(r.pos[0])
		if err != nil {
			return err
		}
		b, err := r.time(r.pos[1])
		if err != nil {
			return err
		}
		o := project.Op{Op: "range.delete", From: &a, To: &b}
		if t := r.flag["tracks"]; t != "" {
			o.Tracks = strings.Split(t, ",")
		}
		if r.flag["leave-gap"] != "" {
			o.Mode = "leave-gap"
		}
		return ap(o)
	case "speed":
		if err := r.need(2, "speed <ids...> 1.5"); err != nil {
			return err
		}
		n := len(r.pos) - 1
		v, err := strconv.ParseFloat(strings.TrimSuffix(r.pos[n], "x"), 64)
		if err != nil {
			return fmt.Errorf("%q is not a speed", r.pos[n])
		}
		return ap(project.Op{Op: "clip.speed", IDs: r.pos[:n], Value: &v, Ripple: ripple})
	case "ramp":
		if err := r.need(2, "ramp <ids...> "+strings.Join(project.RampNames(), "|")+"|none|3,0.5,3 [strength=1]"); err != nil {
			return err
		}
		n := len(r.pos) - 1
		o := project.Op{Op: "clip.ramp", IDs: r.pos[:n], Kind: r.pos[n]}
		if strings.Contains(o.Kind, ",") {
			for _, s := range strings.Split(o.Kind, ",") {
				v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
				if err != nil {
					return fmt.Errorf("%q is not a speed", s)
				}
				o.Curve = append(o.Curve, v)
			}
			o.Kind = ""
		}
		if s, ok := r.raw["strength"]; ok {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return fmt.Errorf("%q is not a strength", s)
			}
			o.Value = &v
		}
		if err := ap(o); err != nil {
			return err
		}
		p, _ := r.s.Store.Get()
		for _, id := range r.pos[:n] {
			if _, c := p.FindClip(id); c != nil && len(c.Ramp) > 1 {
				lo, hi := math.Inf(1), 0.0
				for t := 0.0; t <= c.Duration; t += p.Frame() {
					lo, hi = math.Min(lo, c.RateAt(t)), math.Max(hi, c.RateAt(t))
				}
				fmt.Fprintf(r.out, "  %s runs from %.2gx to %.2gx\n", id, lo, hi)
				if m := p.FindMedia(c.MediaID); m != nil && lo*m.FPS < 14 {
					fmt.Fprintf(r.out, "  At its slowest it shows only %.0f pictures a second and will look jerky. Use a faster clip speed first (offcut speed %s %.2g), or a lower strength\n", lo*m.FPS, id, c.Speed*14/(lo*m.FPS)+0.1)
				}
			}
		}
		return nil
	case "sounds":
		for _, s := range sfx.All {
			fmt.Fprintf(r.out, "%-10s %5.2fs  %s\n", s.ID, s.Seconds, s.About)
		}
		return nil
	case "sound":
		if err := r.need(1, "sound <name> [--at t] [--for seconds] [volume=1]. `offcut sounds` lists them"); err != nil {
			return err
		}
		at := 0.0
		if t := T("at"); t != nil {
			at = *t
		}
		long := 0.0
		if t := T("for", "duration"); t != nil {
			long = *t
		}
		if terr != nil {
			return terr
		}
		id, err := r.s.Sound(r.ctx, r.who, r.pos[0], at, long, r.kv)
		if err != nil {
			return err
		}
		r.p, _ = r.s.Store.Get()
		_, c := r.p.FindClip(id)
		fmt.Fprintf(r.out, "%s  %s, %.2f to %.2f\n", id, r.pos[0], c.Start, c.End())
		return nil
	case "transition":
		if err := r.need(2, "transition <ids...> crossfade [seconds]"); err != nil {
			return err
		}
		o := project.Op{Op: "transition.set"}
		for _, a := range r.pos {
			if slices.Contains(project.Transitions, a) {
				o.Kind = a
			} else if d, err := r.time(a); err == nil && o.Kind != "" {
				o.Duration = &d
			} else {
				o.IDs = append(o.IDs, a)
			}
		}
		return ap(o)
	case "duplicate", "detach", "group", "ungroup":
		if err := r.need(1, cmd+" <ids...>"); err != nil {
			return err
		}
		return ap(project.Op{Op: "clip." + cmd, IDs: r.pos})
	case "gaps":
		return ap(project.Op{Op: "gaps.close", Track: r.flag["track"]})
	case "remove-silence":
		return r.removeSilence()
	case "captions":
		return r.captions()
	case "track":
		if err := r.need(2, "track add video | track set V1 muted=true | track remove V3"); err != nil {
			return err
		}
		switch r.pos[0] {
		case "add":
			return ap(project.Op{Op: "track.add", Kind: r.pos[1]})
		case "set":
			return ap(project.Op{Op: "track.set", ID: r.pos[1], Set: r.kv})
		case "remove":
			return ap(project.Op{Op: "track.remove", ID: r.pos[1]})
		}
		return fmt.Errorf("track can add, set or remove")
	case "marker":
		if err := r.need(1, `marker <t> "Label"`); err != nil {
			return err
		}
		t, err := r.time(r.pos[0])
		if err != nil {
			return err
		}
		return ap(project.Op{Op: "marker.add", At: &t, Text: strings.Join(r.pos[1:], " ")})
	case "project":
		if len(r.kv) == 0 {
			return errors.New(`usage: offcut project name="..." width=1080 height=1920 fps=30`)
		}
		return ap(project.Op{Op: "project.set", Set: r.kv})
	case "batch":
		in := r.c.Stdin
		if len(r.pos) > 0 {
			b, err := os.ReadFile(r.path(r.pos[0]))
			if err != nil {
				return err
			}
			in = string(b)
		}
		d := json.NewDecoder(strings.NewReader(in))
		d.DisallowUnknownFields()
		var ops []project.Op
		if err := d.Decode(&ops); err != nil {
			return fmt.Errorf("batch needs a JSON list of operations: %w", err)
		}
		return ap(ops...)

	case "undo", "redo":
		var u project.UndoResult
		var err error
		switch {
		case r.flag["task"] != "":
			if r.c.Task == "" {
				return errors.New("this is not running inside a task")
			}
			u, err = r.s.Store.UndoTask(r.c.Task, false)
		case cmd == "undo":
			u, err = r.s.Store.Undo(r.who.Name)
		default:
			u, err = r.s.Store.Redo(r.who.Name)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(r.out, "%s: %s", map[string]string{"undo": "Undone", "redo": "Redone"}[cmd], u.Label)
		if u.Kept > 0 {
			fmt.Fprintf(r.out, " (%d later changes were kept)", u.Kept)
		}
		fmt.Fprintln(r.out)
		return nil

	case "export":
		j := render.Job{Preset: r.flag["preset"], Encoder: r.flag["encoder"]}
		if j.Preset == "" {
			j.Preset = "standard"
			for _, p := range render.Presets {
				if e := strings.ToLower(filepath.Ext(r.flag["out-file"])); e != "" && e != ".mp4" && e == "."+p.Ext {
					j.Preset = p.ID
				}
			}
		}
		if o := r.flag["out-file"]; o != "" {
			j.Out = r.path(o)
			if _, err := os.Stat(j.Out); err == nil && r.flag["overwrite"] == "" {
				return fmt.Errorf("%s already exists. Choose another name or add --overwrite", j.Out)
			}
		}
		if t := T("from"); t != nil {
			j.From = *t
		}
		if t := T("to"); t != nil {
			j.To = *t
		}
		if terr != nil {
			return terr
		}
		if j.Encoder == "auto" {
			j.Encoder = ""
			if e := render.Encoders(); len(e) > 0 {
				j.Encoder = e[0]
			}
		} else if j.Encoder != "" && !slices.Contains(render.Encoders(), j.Encoder) {
			return fmt.Errorf("%s does not work on this machine. Working: %v", j.Encoder, render.Encoders())
		}
		e, err := r.s.StartExport(j)
		if err != nil {
			return err
		}
		last := -1
		d, err := r.s.WaitExport(r.ctx, e, func(x app.Export) {
			if n := int(x.Progress * 10); n != last {
				last = n
				fmt.Fprintf(r.out, "%3.0f%% %s\n", x.Progress*100, x.Step)
			}
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(r.out, "Exported %.2fs in %.1fs (%d of %d pieces reused, %.1f MB)\n%s\n", d.Stats.Seconds, d.Stats.Took, d.Stats.Reused, d.Stats.Pieces, float64(d.Stats.Bytes)/1e6, d.Out)
		return nil

	case "ask":
		if err := r.need(1, `ask "what you want"`); err != nil {
			return err
		}
		if r.c.Task != "" {
			return errors.New("agents cannot start other agents")
		}
		sc := app.Scope{From: T("from"), To: T("to"), At: T("at")}
		if c := r.flag["clips"]; c != "" {
			sc.Clips = strings.Split(c, ",")
		}
		if terr != nil {
			return terr
		}
		t, err := r.s.Ask(r.flag["agent"], strings.Join(r.pos, " "), sc, r.flag["reply"])
		if err != nil {
			return err
		}
		if r.flag["no-wait"] != "" {
			fmt.Fprintln(r.out, t.ID)
			return nil
		}
		t, err = r.s.WaitTask(r.ctx, t.ID)
		if err != nil {
			return err
		}
		if n := len(t.Log); n > 0 {
			fmt.Fprintln(r.out, t.Log[n-1].Text)
		}
		fmt.Fprintf(r.out, "Continue with: offcut ask --reply %s \"...\"\n", t.ID)
		if t.Status != "done" {
			return fmt.Errorf("the task %s", t.Status)
		}
		return nil
	}
	return nil
}

func (r *run) silent(m *project.Media) ([]media.Range, error) {
	db, err := r.fnum("db", -35)
	if err != nil {
		return nil, err
	}
	mn, err := r.fnum("min", 0.5)
	if err != nil {
		return nil, err
	}
	return media.Silences(r.ctx, m, db, math.Max(0.05, mn))
}

// removeSilence cuts the quiet parts of one clip out of the whole edit, so
// titles and music stay in step.
func (r *run) removeSilence() error {
	if err := r.need(1, "remove-silence <clip>"); err != nil {
		return err
	}
	_, c := r.p.FindClip(r.pos[0])
	if c == nil || c.Kind != "media" {
		return fmt.Errorf("no footage clip %q", r.pos[0])
	}
	m := r.p.FindMedia(c.MediaID)
	pad, err := r.fnum("pad", 0.1)
	if err != nil {
		return err
	}
	rs, err := r.silent(m)
	if err != nil {
		return err
	}
	var cuts [][2]float64
	for _, x := range rs {
		a := math.Max(c.Start+(x.From+pad-c.In)/c.Speed, c.Start)
		b := math.Min(c.Start+(x.To-pad-c.In)/c.Speed, c.End())
		if b-a > 2*r.p.Frame() {
			cuts = append(cuts, [2]float64{a, b})
		}
	}
	if len(cuts) == 0 {
		fmt.Fprintln(r.out, "No silence to remove")
		return nil
	}
	res, err := r.s.Store.Apply(r.who, fmt.Sprintf("Remove %d silences", len(cuts)), []project.Op{{Op: "range.delete", Ranges: cuts}})
	if err != nil {
		return err
	}
	p, _ := r.s.Store.Get()
	fmt.Fprintf(r.out, "%s. The edit went from %.2fs to %.2fs\n", res.Label, r.p.Duration(), p.Duration())
	return nil
}

var srtTime = regexp.MustCompile(`(\d+):(\d\d):(\d\d)[,.](\d{1,3})\s*-->\s*(\d+):(\d\d):(\d\d)[,.](\d{1,3})`)

func (r *run) captions() error {
	if err := r.need(1, "captions auto [--lang en] | captions <file.srt> | captions export <file.srt>"); err != nil {
		return err
	}
	if r.pos[0] == "auto" {
		n, err := r.s.Caption(r.ctx, r.who, r.flag["lang"], nil)
		if err != nil {
			return err
		}
		fmt.Fprintf(r.out, "Added %d captions from what is said\n", n)
		return nil
	}
	if r.pos[0] == "export" {
		if err := r.need(2, "captions export <file.srt>"); err != nil {
			return err
		}
		var cs []*project.Clip
		for _, t := range r.p.Tracks {
			if t.Name == "Captions" {
				cs = t.Clips
			}
		}
		if cs == nil {
			return errors.New("there is no Captions track")
		}
		ts := func(v float64) string {
			ms := int(math.Round(v * 1000))
			return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
		}
		var b strings.Builder
		for i, c := range cs {
			if c.Text != nil {
				fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, ts(c.Start), ts(c.End()), c.Text.Content)
			}
		}
		fmt.Fprintln(r.out, r.path(r.pos[1]))
		return os.WriteFile(r.path(r.pos[1]), []byte(b.String()), 0o644)
	}
	b, err := os.ReadFile(r.path(r.pos[0]))
	if err != nil {
		return err
	}
	shift := 0.0
	if t, err := r.ftime("at"); err != nil {
		return err
	} else if t != nil {
		shift = *t
	}
	var lines []media.Word
	for _, blk := range regexp.MustCompile(`\n\s*\n`).Split(strings.ReplaceAll(string(b), "\r", ""), -1) {
		loc := srtTime.FindStringSubmatchIndex(blk)
		if loc == nil {
			continue
		}
		g := srtTime.FindStringSubmatch(blk)
		at := func(i int) float64 {
			h, _ := strconv.Atoi(g[i])
			m, _ := strconv.Atoi(g[i+1])
			s, _ := strconv.Atoi(g[i+2])
			ms, _ := strconv.Atoi((g[i+3] + "00")[:3])
			return float64(h*3600+m*60+s) + float64(ms)/1000
		}
		_, rest, _ := strings.Cut(blk[loc[1]:], "\n")
		lines = append(lines, media.Word{From: at(1) + shift, To: at(5) + shift, Text: regexp.MustCompile(`<[^>]+>`).ReplaceAllString(rest, "")})
	}
	if len(lines) == 0 {
		return errors.New("no captions found in that file")
	}
	n, id, err := r.s.AddCaptions(r.who, lines, false)
	if err != nil {
		return err
	}
	fmt.Fprintf(r.out, "Added %d captions on %s\n", n, id)
	return nil
}
