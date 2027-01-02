package app

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"offcut/internal/graphic"
	"offcut/internal/media"
	"offcut/internal/project"
)

//go:embed guide.md
var Guide string

//go:embed scenes.md
var SceneGuide string

type Region struct{ X, Y, W, H float64 } // fractions of the frame, from the top left

// Scope is what the user was pointing at when they asked.
type Scope struct {
	Clips  []string `json:"clips,omitempty"`
	From   *float64 `json:"from,omitempty"`
	To     *float64 `json:"to,omitempty"`
	At     *float64 `json:"at,omitempty"` // playhead
	Region *Region  `json:"region,omitempty"`
}

type LogLine struct {
	Kind string `json:"kind"` // you, say, do, error
	Text string `json:"text"`
}

type Task struct {
	ID      string    `json:"id"`
	Agent   string    `json:"agent"`
	Prompt  string    `json:"prompt"` // latest message
	Scope   Scope     `json:"scope"`
	Status  string    `json:"status"` // running, done, failed, stopped
	Now     string    `json:"now"`    // what it is doing
	Log     []LogLine `json:"log"`
	Resume  string    `json:"resume,omitempty"` // the agent's own session id
	Created time.Time `json:"created"`
	done    chan struct{}
}

func (s *Session) tasksFile() string { return filepath.Join(s.Dir, ".offcut", "tasks.json") }

func (s *Session) loadTasks() {
	b, err := os.ReadFile(s.tasksFile())
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, &s.tasks)
	for _, t := range s.tasks {
		if t.Status == "running" {
			t.Status = "stopped"
		}
	}
}

// saveTasks expects s.mu to be held.
func (s *Session) saveTasks() {
	ts := s.tasks
	if len(ts) > 100 {
		ts = ts[len(ts)-100:]
	}
	if b, err := json.Marshal(ts); err == nil {
		_ = os.WriteFile(s.tasksFile(), b, 0o644)
	}
}

func (t *Task) copy() Task { c := *t; c.Log = append([]LogLine{}, t.Log...); return c }

func (s *Session) Tasks() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := []Task{}
	for _, t := range s.tasks {
		o = append(o, t.copy())
	}
	return o
}

func (s *Session) Task(id string) (Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tasks {
		if t.ID == id {
			return t.copy(), true
		}
	}
	return Task{}, false
}

func agentPath(st Settings, agent string) (string, error) {
	p, name := st.ClaudePath, "claude"
	if agent == "codex" {
		p, name = st.CodexPath, "codex"
	}
	if p == "" {
		p = name
	}
	if r, err := exec.LookPath(p); err == nil {
		return r, nil
	}
	if h, err := os.UserHomeDir(); err == nil && p == name { // GUI apps often start without the shell's PATH
		for _, d := range []string{".local/bin", ".claude/local", ".npm-global/bin", ".bun/bin", "bin"} {
			if r, err := exec.LookPath(filepath.Join(h, d, name)); err == nil {
				return r, nil
			}
		}
	}
	install := "npm install -g @anthropic-ai/claude-code"
	if agent == "codex" {
		install = "npm install -g @openai/codex"
	}
	return "", fmt.Errorf("%s is not installed. Run `%s`, sign in once in a terminal, then try again. If it lives somewhere unusual, set its path in Settings", name, install)
}

// Agents reports which agents can be started.
func Agents() map[string]bool {
	st := LoadSettings()
	_, a := agentPath(st, "claude")
	_, b := agentPath(st, "codex")
	return map[string]bool{"claude": a == nil, "codex": b == nil}
}

// SignedIn asks an agent whether it is ready to work: "missing", "in", "out",
// or "unknown" when it will not say.
func SignedIn(ctx context.Context, agent string) string {
	st := LoadSettings()
	bin, err := agentPath(st, agent)
	if err != nil {
		return "missing"
	}
	if st.ProxyURL != "" {
		return "in" // the proxy has its own key
	}
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	args := []string{"auth", "status"}
	if agent == "codex" {
		args = []string{"login", "status"}
	}
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	var r struct{ LoggedIn *bool }
	switch {
	case json.Unmarshal(out, &r) == nil && r.LoggedIn != nil:
		if *r.LoggedIn {
			return "in"
		}
		return "out"
	case agent == "codex" && err == nil:
		return "in"
	case agent == "codex" && ctx.Err() == nil:
		return "out"
	}
	return "unknown"
}

// Ask starts a task, or continues one when parent is set.
func (s *Session) Ask(agent, prompt string, scope Scope, parent string) (Task, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return Task{}, errors.New("say what you want changed")
	}
	if s.URL == "" {
		return Task{}, errors.New("agents need a running session")
	}
	st := LoadSettings()
	if agent == "" {
		agent = st.Agent
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var t *Task
	if parent != "" {
		for _, x := range s.tasks {
			if x.ID == parent {
				t = x
			}
		}
		if t == nil {
			return Task{}, fmt.Errorf("no task %q", parent)
		}
		if t.Status == "running" {
			return Task{}, errors.New("it is still working. Stop it first, or start a new request")
		}
		agent = t.Agent
	}
	if agent != "claude" && agent != "codex" {
		return Task{}, fmt.Errorf("agent must be claude or codex")
	}
	bin, err := agentPath(st, agent)
	if err != nil {
		return Task{}, err
	}
	if t == nil {
		t = &Task{ID: s.id("t"), Agent: agent, Created: time.Now()}
		s.tasks = append(s.tasks, t)
	}
	if len(scope.Clips) > 0 || scope.From != nil || scope.Region != nil || parent == "" {
		t.Scope = scope
	}
	t.Prompt, t.Status, t.Now, t.done = prompt, "running", "Reading the edit", make(chan struct{})
	t.Log = append(t.Log, LogLine{"you", prompt})
	p, rev := s.Store.Get()
	s.seen[t.ID] = rev
	ctx, cancel := context.WithCancel(s.ctx)
	s.running[t.ID] = cancel
	msg := brief(p, t.Scope, prompt)
	s.saveTasks()
	c := t.copy()
	s.wg.Add(1)
	go s.run(ctx, cancel, t, st, bin, msg)
	go s.emit(Event{"task", c})
	return c, nil
}

func (s *Session) StopTask(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.running[id]; c != nil {
		c()
	}
}

func (s *Session) WaitTask(ctx context.Context, id string) (Task, error) {
	s.mu.Lock()
	var d chan struct{}
	for _, t := range s.tasks {
		if t.ID == id {
			d = t.done
		}
	}
	s.mu.Unlock()
	if d != nil {
		select {
		case <-d:
		case <-ctx.Done():
			s.StopTask(id)
			<-d
		}
	}
	t, ok := s.Task(id)
	if !ok {
		return t, fmt.Errorf("no task %q", id)
	}
	return t, nil
}

// brief gives the agent the request, what it points at, and the edit as it is
// now, so it can usually start changing things straight away.
func brief(p *project.Project, sc Scope, prompt string) string {
	var b strings.Builder
	b.WriteString("The edit right now:\n\n" + Describe(p) + "\n")
	if len(sc.Clips) > 0 {
		var ds []string
		for _, id := range sc.Clips {
			if t, c := p.FindClip(id); c != nil {
				ds = append(ds, fmt.Sprintf("%s (%q on %s, %.2f to %.2f)", id, c.Name, t.ID, c.Start, c.End()))
			}
		}
		b.WriteString("The user selected: " + strings.Join(ds, ", ") + "\n")
	}
	if sc.From != nil && sc.To != nil {
		fmt.Fprintf(&b, "The user selected the time from %.2f to %.2f. Split clips at the edges if only this part should change.\n", *sc.From, *sc.To)
	}
	if sc.Region != nil {
		r := *sc.Region
		fmt.Fprintf(&b, "The user drew a box on the picture: centre x=%.3f y=%.3f (as offsets for x and y settings), %.0f%% wide, %.0f%% tall. Look at `offcut frame` at the playhead to see what is there.\n", r.X+r.W/2-0.5, r.Y+r.H/2-0.5, r.W*100, r.H*100)
	}
	if sc.At != nil {
		fmt.Fprintf(&b, "Playhead: %.2f\n", *sc.At)
	}
	b.WriteString("\nThe user asks:\n" + prompt + "\n")
	return b.String()
}

func (s *Session) command(ctx context.Context, t *Task, st Settings, bin, msg string) *exec.Cmd {
	var args []string
	env := map[string]string{"OFFCUT_URL": s.URL, "OFFCUT_TOKEN": s.Token, "OFFCUT_TASK": t.ID, "OFFCUT_AGENT": t.Agent, "PATH": binDir() + string(os.PathListSeparator) + os.Getenv("PATH")}
	if t.Agent == "claude" {
		args = []string{"-p", "--output-format", "stream-json", "--verbose", "--append-system-prompt", Guide}
		if st.AllowShell {
			args = append(args, "--allowedTools", "Bash,Read,Write,Edit,Glob,Grep,WebSearch,WebFetch")
		} else {
			args = append(args, "--tools", "Bash,Read", "--allowedTools", "Bash(offcut *),Read")
		}
		if st.ClaudeModel != "" {
			args = append(args, "--model", st.ClaudeModel)
		}
		if t.Resume != "" {
			args = append(args, "--resume", t.Resume)
		}
		if st.ProxyURL != "" {
			env["ANTHROPIC_BASE_URL"] = st.ProxyURL
			if st.ProxyKey != "" {
				env["ANTHROPIC_AUTH_TOKEN"] = st.ProxyKey
			}
		}
	} else {
		args = []string{"exec", "--json", "--skip-git-repo-check", "--sandbox", "workspace-write", "-c", "sandbox_workspace_write.network_access=true", "-C", s.Dir}
		if st.CodexModel != "" {
			args = append(args, "--model", st.CodexModel)
		}
		if st.ProxyURL != "" {
			q, _ := json.Marshal(st.ProxyURL)
			args = append(args, "-c", `model_provider="offcut_proxy"`, "-c", `model_providers.offcut_proxy.name="Proxy"`, "-c", "model_providers.offcut_proxy.base_url="+string(q),
				"-c", `model_providers.offcut_proxy.wire_api="responses"`, "-c", `model_providers.offcut_proxy.env_key="OFFCUT_PROXY_KEY"`)
			env["OFFCUT_PROXY_KEY"] = st.ProxyKey
		}
		if t.Resume != "" {
			args = append(args, "resume", t.Resume)
		} else {
			msg = Guide + "\n\n---\n\n" + msg
		}
		args = append(args, "-") // prompt on stdin
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	ownGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = s.Dir
	cmd.Stdin = strings.NewReader(msg)
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if _, set := env[k]; !set && k != "CLAUDECODE" && k != "CLAUDE_CODE_ENTRYPOINT" {
			cmd.Env = append(cmd.Env, e)
		}
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd
}

// binDir holds a link named offcut, so agents find it whatever this file is called.
func binDir() string {
	d := filepath.Join(media.CacheDir(), "bin")
	exe, err := os.Executable()
	if err != nil {
		return d
	}
	_ = os.MkdirAll(d, 0o755)
	if runtime.GOOS == "windows" {
		_ = os.WriteFile(filepath.Join(d, "offcut.cmd"), []byte("@\""+exe+"\" %*\r\n"), 0o755)
		return d
	}
	l := filepath.Join(d, "offcut")
	if cur, _ := os.Readlink(l); cur != exe {
		_ = os.Remove(l)
		_ = os.Symlink(exe, l)
	}
	return d
}

func (s *Session) run(ctx context.Context, cancel context.CancelFunc, t *Task, st Settings, bin, msg string) {
	defer s.wg.Done()
	defer cancel()
	push := func(f func()) {
		s.mu.Lock()
		f()
		c := t.copy()
		s.mu.Unlock()
		s.emit(Event{"task", c})
	}
	cmd := s.command(ctx, t, st, bin, msg)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	failure, broken := "", false
	if err == nil {
		sc := bufio.NewScanner(pipe)
		sc.Buffer(make([]byte, 1<<20), 64<<20) // image results come back on one line
		for sc.Scan() {
			for _, e := range safeParse(t.Agent, sc.Bytes()) {
				push(func() {
					switch e.kind {
					case "session":
						t.Resume = e.text
					case "do":
						t.Now = e.text
						t.Log = append(t.Log, LogLine{"do", e.text})
					case "say":
						t.Now = e.text
						t.Log = append(t.Log, LogLine{"say", e.text})
					case "fail":
						failure = e.text
					}
				})
			}
		}
		if e := sc.Err(); e != nil && ctx.Err() == nil { // stop reading and the agent would wait forever
			broken, failure = true, "could not read the agent's reply: "+e.Error()
			cancel()
		}
		err = cmd.Wait()
	}
	push(func() {
		delete(s.running, t.ID)
		t.Now = ""
		switch {
		case ctx.Err() != nil && !broken: // stopped by the person
			t.Status = "stopped"
		case err != nil || failure != "":
			t.Status = "failed"
			if failure == "" {
				failure = strings.TrimSpace(media.LastLines(errb.String(), 3))
			}
			if failure == "" {
				failure = err.Error()
			}
			t.Log = append(t.Log, LogLine{"error", failure})
		default:
			t.Status = "done"
		}
		s.saveTasks()
		close(t.done)
	})
}

type agentEvent struct{ kind, text string }

// safeParse skips a line it cannot make sense of, so that a new agent version
// with a surprising reply cannot take the editor down.
func safeParse(agent string, line []byte) (out []agentEvent) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "offcut: unreadable reply from %s: %v\n", agent, r)
			out = nil
		}
	}()
	return parse(agent, line)
}

// parse reads one line of `claude -p --output-format stream-json` or `codex exec --json`.
func parse(agent string, line []byte) []agentEvent {
	var out []agentEvent
	if agent == "claude" {
		var e struct {
			Type, Subtype, Session_id, Result string
			Is_error                          bool
			Parent_tool_use_id                *string
			Message                           struct {
				Content json.RawMessage
			}
		}
		if json.Unmarshal(line, &e) != nil {
			return nil
		}
		switch e.Type {
		case "system":
			if e.Subtype == "init" {
				out = append(out, agentEvent{"session", e.Session_id})
			}
		case "assistant":
			var cs []struct {
				Type, Text, Name string
				Input            struct{ Command, Description, File_path string }
			}
			_ = json.Unmarshal(e.Message.Content, &cs)
			for _, c := range cs {
				switch {
				case c.Type == "text" && strings.TrimSpace(c.Text) != "":
					out = append(out, agentEvent{"say", strings.TrimSpace(c.Text)})
				case c.Type == "tool_use" && c.Name == "Bash":
					out = append(out, agentEvent{"do", Plain(c.Input.Command)})
				case c.Type == "tool_use" && c.Name == "Read":
					out = append(out, agentEvent{"do", "Looking at the picture"})
				case c.Type == "tool_use":
					out = append(out, agentEvent{"do", c.Name})
				}
			}
		case "result":
			if e.Is_error || (e.Subtype != "" && e.Subtype != "success") {
				m := e.Result
				if m == "" {
					m = "Claude stopped early (" + strings.ReplaceAll(e.Subtype, "_", " ") + ")"
				}
				out = append(out, agentEvent{"fail", m})
			}
		}
		return out
	}
	var e struct {
		Type, Thread_id, Message string
		Error                    struct{ Message string }
		Item                     struct{ Type, Text, Command string }
	}
	if json.Unmarshal(line, &e) != nil {
		return nil
	}
	switch {
	case e.Type == "thread.started":
		out = append(out, agentEvent{"session", e.Thread_id})
	case e.Type == "item.started" && e.Item.Type == "command_execution":
		out = append(out, agentEvent{"do", Plain(e.Item.Command)})
	case e.Type == "item.completed" && e.Item.Type == "agent_message":
		out = append(out, agentEvent{"say", strings.TrimSpace(e.Item.Text)})
	case e.Type == "turn.failed":
		out = append(out, agentEvent{"fail", e.Error.Message})
	}
	return out
}

// Plain turns a shell command into words a beginner can follow.
func Plain(cmd string) string {
	i := strings.Index(cmd, "offcut ")
	if i < 0 {
		return "Running a command"
	}
	f := strings.Fields(cmd[i:])
	if len(f) < 2 {
		return "Working"
	}
	if d, ok := map[string]string{
		"timeline": "Reading the timeline", "clip": "Reading a clip", "media": "Checking the media", "frame": "Looking at a frame", "sheet": "Looking through the edit",
		"look": "Watching a source clip", "silences": "Listening for silence", "scenes": "Finding scene cuts", "transcribe": "Transcribing speech", "import": "Importing files",
		"add": "Adding a clip", "text": "Adding a title", "color": "Adding a colour", "set": "Adjusting a clip", "move": "Moving a clip", "trim": "Trimming a clip",
		"split": "Splitting a clip", "delete": "Deleting a clip", "cut": "Cutting a section", "speed": "Changing speed", "transition": "Adding a transition",
		"remove-silence": "Removing silence", "captions": "Adding captions", "batch": "Making several edits", "export": "Exporting", "undo": "Undoing a step",
		"track": "Changing a track", "marker": "Adding a marker", "project": "Changing project settings", "gaps": "Closing gaps", "detach": "Detaching sound", "duplicate": "Duplicating a clip",
		"graphic": "Drawing a graphic", "graphics": "Browsing graphics", "effect": "Adding an effect", "effects": "Browsing effects", "key": "Animating", "greenscreen": "Removing the green screen", "adjust": "Grading everything below", "freeze": "Freezing a frame", "beats": "Finding the beat", "duck": "Lowering music under speech", "match": "Matching the look", "process": "Improving the footage",
		"history": "Checking recent changes", "guide": "Reading the guide", "fonts": "Checking fonts"}[f[1]]; ok {
		return d
	}
	return "Working"
}

// News tells an agent what changed behind its back since its last command.
func (s *Session) News(task string) string {
	if task == "" {
		return ""
	}
	s.mu.Lock()
	last, ok := s.seen[task]
	s.mu.Unlock()
	_, rev := s.Store.Get()
	es := s.Store.Since(last, task)
	s.mu.Lock()
	s.seen[task] = rev
	s.mu.Unlock()
	if !ok || len(es) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nNote: while you were working, someone else changed the edit:\n")
	for _, e := range es {
		who := "The user"
		if e.Actor.Task != "" {
			who = "Another agent"
		}
		fmt.Fprintf(&b, "  %s: %s %s\n", who, e.Label, strings.Join(e.Clips, " "))
	}
	b.WriteString("Run `offcut timeline` if that affects you, and keep their changes.\n")
	return b.String()
}

// writeAgentNotes lets a Claude or Codex session started by hand in the project
// folder know how to edit it.
func writeAgentNotes(dir string) {
	txt := "This folder is an Offcut video project. Edit it only with the `offcut` command, never by\nchanging project.offcut directly. Run `offcut guide` first; it explains everything.\n"
	for _, n := range []string{"AGENTS.md", "CLAUDE.md"} {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err != nil {
			_ = os.WriteFile(p, []byte(txt), 0o644)
		}
	}
}

// Describe prints the edit compactly: every id and time, and only settings that
// differ from the defaults.
func Describe(p *project.Project) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %dx%d  %g fps  %.2fs long\n", p.Name, p.Width, p.Height, p.FPS, p.Duration())
	main := "" // an empty stretch matters on the lowest picture track; titles and sounds have them everywhere
	for _, t := range p.Tracks {
		if t.Kind == "video" {
			main = t.ID
		}
	}
	for _, t := range p.Tracks {
		var fl []string
		for k, v := range map[string]bool{"muted": t.Muted, "hidden": t.Hidden, "locked": t.Locked} {
			if v {
				fl = append(fl, k)
			}
		}
		n := ""
		if t.Name != t.ID {
			n = " " + t.Name
		}
		fmt.Fprintf(&b, "%s %s%s %s\n", t.ID, t.Kind, n, strings.Join(fl, " "))
		if len(t.Clips) == 0 {
			b.WriteString("  (empty)\n")
		}
		at := 0.0
		for _, c := range t.Clips {
			if c.Start > at+p.Frame()/2 && t.ID == main {
				fmt.Fprintf(&b, "  -- gap %.2f to %.2f\n", at, c.Start)
			}
			at = c.End()
			fmt.Fprintf(&b, "  %-5s %7.2f to %7.2f  %s\n", c.ID, c.Start, c.End(), clipLine(p, c))
		}
	}
	if len(p.Markers) > 0 {
		b.WriteString("Markers:")
		for _, m := range p.Markers {
			fmt.Fprintf(&b, " %.2f %q", m.Time, m.Label)
		}
		b.WriteString("\n")
	}
	if len(p.Media) > 0 {
		used, n := p.Media, 0
		if len(used) > 12 { // a long list would bury the edit
			on := map[string]bool{}
			for _, t := range p.Tracks {
				for _, c := range t.Clips {
					on[c.MediaID] = true
				}
			}
			used = nil
			for _, m := range p.Media {
				if on[m.ID] {
					used = append(used, m)
				} else {
					n++
				}
			}
		}
		b.WriteString("Media:\n" + describeMedia(used))
		if n > 0 {
			fmt.Fprintf(&b, "  and %d more not on the timeline. See `offcut media`\n", n)
		}
	}
	return b.String()
}

func DescribeMedia(p *project.Project) string { return describeMedia(p.Media) }

func describeMedia(ms []*project.Media) string {
	var b strings.Builder
	for _, m := range ms {
		fmt.Fprintf(&b, "  %-5s %-5s %s", m.ID, m.Kind, m.Name)
		if m.Kind != "image" {
			fmt.Fprintf(&b, "  %.2fs", m.Duration)
		}
		if m.Width > 0 {
			fmt.Fprintf(&b, "  %dx%d", m.Width, m.Height)
		}
		if m.Kind == "video" {
			fmt.Fprintf(&b, "  %.4g fps", m.FPS)
			if !m.HasAudio {
				b.WriteString("  no sound")
			}
		}
		if m.Note != "" {
			fmt.Fprintf(&b, "  note: %s", m.Note)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func clipLine(p *project.Project, c *project.Clip) string {
	var s []string
	switch c.Kind {
	case "text":
		s = append(s, fmt.Sprintf("title %q", c.Text.Content))
	case "color":
		s = append(s, "colour "+c.Fill)
	case "adjust":
		s = append(s, "adjustment of everything below")
	case "graphic":
		n := c.Graphic.Template
		if n == "" {
			n = "custom SVG"
		}
		s = append(s, "graphic "+n)
		for _, f := range graphic.Fields(c.Graphic.SVG) {
			v, ok := c.Graphic.Values[f.Name]
			if !ok {
				v = f.Default
			}
			s = append(s, fmt.Sprintf("%s=%q", f.Name, v))
		}
	default:
		s = append(s, c.MediaID+" "+c.Name)
		if m := p.FindMedia(c.MediaID); m != nil && m.Kind != "image" {
			s = append(s, fmt.Sprintf("[source %.2f-%.2f]", c.In, c.In+c.Duration*c.Speed))
		}
	}
	add := func(ok bool, f string, a ...any) {
		if ok {
			s = append(s, fmt.Sprintf(f, a...))
		}
	}
	add(math.Abs(c.Speed-1) > 1e-6, "speed=%.3g", c.Speed)
	add(len(c.Ramp) > 1, "speed-curve=%.3g", c.Ramp)
	add(c.Transition.Type != "none", "enters:%s %gs", c.Transition.Type, c.Transition.Duration)
	add(c.Muted, "muted")
	add(c.Group != "", "group=%s", c.Group)
	add(c.Volume != 1, "volume=%g", c.Volume)
	add(c.Denoise, "denoise")
	add(c.Normalize, "normalize")
	add(c.FadeIn > 0, "fadeIn=%g", c.FadeIn)
	add(c.FadeOut > 0, "fadeOut=%g", c.FadeOut)
	add(c.Fit != "contain", "fit=%s", c.Fit)
	add(c.X != 0, "x=%.4g", c.X)
	add(c.Y != 0, "y=%.4g", c.Y)
	add(c.Scale != 1, "scale=%.4g", c.Scale)
	add(c.Rotation != 0, "rotation=%.4g", c.Rotation)
	add(c.Opacity != 1, "opacity=%.4g", c.Opacity)
	add(c.FlipH, "flipH")
	add(c.Motion != "none", "motion=%s", c.Motion)
	add(c.Reverse, "backwards")
	add(c.Freeze, "frozen")
	add(c.Blend != "normal", "blend=%s", c.Blend)
	add(c.Key.On, "greenscreen=%s", c.Key.Color)
	add(c.Mask.Shape != "none", "mask=%s", c.Mask.Shape)
	add(c.Crop != project.Crop{}, "cropped")
	add(c.LUT != "", "lut")
	add(c.Voice, "voice")
	add(c.Bass != 0, "bass=%g", c.Bass)
	add(c.Treble != 0, "treble=%g", c.Treble)
	add(c.Pan != 0, "pan=%g", c.Pan)
	for _, e := range c.Effects {
		add(!e.Off, "effect:%s %g", e.Type, e.Amount)
	}
	for p, ks := range c.Keys {
		add(true, "animated:%s(%d keys)", p, len(ks))
	}
	k := c.Color
	add(k.Hue != 0, "color.hue=%.4g", k.Hue)
	add(k.Gamma != 1, "color.gamma=%.4g", k.Gamma)
	add(k.Shadows != 0, "color.shadows=%.4g", k.Shadows)
	add(k.Highlights != 0, "color.highlights=%.4g", k.Highlights)
	add(k.Brightness != 1, "color.brightness=%.4g", k.Brightness)
	add(k.Contrast != 1, "color.contrast=%.4g", k.Contrast)
	add(k.Saturation != 1, "color.saturation=%.4g", k.Saturation)
	add(k.Temperature != 0, "color.temperature=%.4g", k.Temperature)
	add(k.Sepia != 0, "color.sepia=%.4g", k.Sepia)
	add(k.Blur != 0, "color.blur=%.4g", k.Blur)
	if t := c.Text; t != nil {
		add(true, "font=%s size=%g color=%s", t.Font, t.Size, t.Color)
		add(t.Box, "box")
	}
	return strings.Join(s, "  ")
}
