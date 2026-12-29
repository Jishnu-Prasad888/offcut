package server

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"offcut/internal/app"
	"offcut/internal/cli"
	"offcut/internal/project"
)

func start(t *testing.T) (*Server, *app.Session, string) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts")
	}
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cache"))
	bin := filepath.Join(d, "bin")
	_ = os.MkdirAll(bin, 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	// Stand-ins that speak each agent's real output format and edit through the API the CLI uses.
	edit := `curl -s -H "Authorization: Bearer $OFFCUT_TOKEN" "$OFFCUT_URL/api/cli" -d "{\"args\":[\"text\",\"Hi\",\"--at\",\"1\"],\"task\":\"$OFFCUT_TASK\",\"agent\":\"$OFFCUT_AGENT\"}" >&2`
	script := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho \"$@\" > "+d+"/"+name+".args\ncat > "+d+"/"+name+".in\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script("claude", `echo '{"type":"system","subtype":"init","session_id":"sess-1"}'
echo '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"offcut text Hi --at 1"}}]}}'
`+edit+`
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Added a title."}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"ok"}'
`)
	script("codex", `echo '{"type":"thread.started","thread_id":"th-1"}'
echo '{"type":"item.started","item":{"id":"1","type":"command_execution","command":"bash -lc \"offcut text Hi\"","status":"in_progress"}}'
`+edit+`
echo '{"type":"item.completed","item":{"id":"2","type":"agent_message","text":"Added it."}}'
echo '{"type":"turn.completed","usage":{}}'
`)
	v, err := New(fstest.MapFS{"index.html": {Data: []byte("<script>/*OFFCUT*/</script>")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	st, err := project.Create(filepath.Join(d, "p"), "p", 1280, 720, 30)
	if err != nil {
		t.Fatal(err)
	}
	return v, v.Use(st), d
}

func wait(t *testing.T, s *app.Session, id string) app.Task {
	ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	k, err := s.WaitTask(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestBothAgentsEditAndResume(t *testing.T) {
	_, s, d := start(t)
	for agent, want := range map[string][]string{
		"claude": {"--output-format stream-json", "--tools Bash,Read", "Bash(offcut *)", "--resume sess-1"},
		"codex":  {"exec --json", "--sandbox workspace-write", "network_access=true", "resume th-1 -"},
	} {
		from := 1.0
		to := 3.0
		k, err := s.Ask(agent, "add a title", app.Scope{From: &from, To: &to}, "")
		if err != nil {
			t.Fatal(err)
		}
		k = wait(t, s, k.ID)
		if k.Status != "done" || k.Resume == "" || !strings.HasPrefix(k.Log[len(k.Log)-1].Text, "Added") {
			t.Fatalf("%s: %+v", agent, k)
		}
		in, _ := os.ReadFile(d + "/" + agent + ".in")
		if !strings.Contains(string(in), "time from 1.00 to 3.00") || !strings.Contains(string(in), "add a title") {
			t.Fatalf("%s prompt: %s", agent, in)
		}
		h := s.Store.Snapshot().History
		if e := h[len(h)-1]; e.Actor.Name != agent || e.Actor.Task != k.ID {
			t.Fatalf("%+v", e)
		}
		if _, err := s.Ask("", "more", app.Scope{}, k.ID); err != nil {
			t.Fatal(err)
		}
		wait(t, s, k.ID)
		args, _ := os.ReadFile(d + "/" + agent + ".args")
		for _, w := range want {
			if !strings.Contains(string(args), w) {
				t.Fatalf("%s arguments lack %q", agent, w)
			}
		}
		if _, err := s.Store.UndoTask(k.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := s.Store.Get()
	if p.Duration() != 0 {
		t.Fatal("undoing both tasks should empty the edit")
	}
}

func TestAgentHearsAboutUserEdits(t *testing.T) {
	_, s, _ := start(t)
	k, err := s.Ask("claude", "x", app.Scope{}, "")
	if err != nil {
		t.Fatal(err)
	}
	wait(t, s, k.ID)
	s.News(k.ID)
	at := 9.0
	if _, err := s.Store.Apply(project.Actor{Name: "you"}, "", []project.Op{{Op: "marker.add", At: &at}}); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := cli.Run(context.Background(), s, cli.Call{Args: []string{"timeline"}, Cwd: s.Dir, Task: k.ID}, &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "The user: Add marker") {
		t.Fatal(b.String())
	}
}

func TestTokenAndHostAreRequired(t *testing.T) {
	v, _, _ := start(t)
	get := func(url, host, tok string) (int, string) {
		r, _ := http.NewRequest("GET", v.URL+url, nil)
		if host != "" {
			r.Host = host
		}
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		x, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer x.Body.Close()
		b, _ := io.ReadAll(x.Body)
		return x.StatusCode, string(b)
	}
	for _, u := range []string{"/", "/api/state", "/api/events", "/media/m1/source"} {
		if c, b := get(u, "", ""); c != 401 || strings.Contains(b, v.Token) {
			t.Fatal(u, c)
		}
	}
	if c, _ := get("/api/state", "evil.example", v.Token); c != 403 {
		t.Fatal("other host names must be refused", c)
	}
	if c, _ := get("/api/state", "", v.Token); c != 200 {
		t.Fatal(c)
	}
}
