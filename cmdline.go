package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"offcut/internal/app"
	"offcut/internal/cli"
	"offcut/internal/project"
	"offcut/internal/server"
)

// command handles everything except opening the window. It returns the exit code.
func command(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := dispatch(ctx, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "offcut:", err)
		return 1
	}
	return 0
}

func dispatch(ctx context.Context, args []string) error {
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Print(cli.Usage)
		return nil
	case "version", "--version":
		fmt.Println("offcut", version)
		return nil
	case "guide":
		fmt.Print(app.Guide)
		return nil
	case "new":
		return newProject(args[1:])
	case "setup":
		return setup(ctx, args[1:])
	case "sample":
		return sampleProject(ctx, args[1:])
	case "serve":
		return serve(ctx, args[1:])
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	c := cli.Call{Cwd: cwd, Task: os.Getenv("OFFCUT_TASK"), Agent: os.Getenv("OFFCUT_AGENT")}
	dir := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--project" && i+1 < len(args) {
			dir = args[i+1]
			i++
		} else if v, ok := strings.CutPrefix(args[i], "--project="); ok {
			dir = v
		} else {
			c.Args = append(c.Args, args[i])
		}
	}
	if len(c.Args) == 0 {
		return errors.New("no command given")
	}
	if c.Args[0] == "batch" && len(c.Args) == 1 || slices.Contains(c.Args[1:], "-") {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		c.Stdin = string(b)
	}

	if u := os.Getenv("OFFCUT_URL"); u != "" && dir == "" { // started by the app
		return forward(ctx, u, os.Getenv("OFFCUT_TOKEN"), c)
	}
	if dir == "" {
		dir = above(cwd)
	} else if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	if u, t, _, ok := server.Find(dir); ok { // also covers "the only window open"
		return forward(ctx, u, t, c)
	}
	if dir == "" {
		return errors.New("no project here. Open one in the app, go to a project folder, or create one with `offcut new <folder>`")
	}

	if c.Args[0] == "ask" { // the agent needs something to talk to
		v, err := server.New(ui())
		if err != nil {
			return err
		}
		defer v.Close()
		if err := v.Open(dir); err != nil {
			return err
		}
		return cli.Run(ctx, v.Session(), c, os.Stdout)
	}
	unlock, err := lock(ctx, dir)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := project.Open(dir)
	if err != nil {
		return err
	}
	s := app.Start(st, nil, false)
	err = cli.Run(ctx, s, c, os.Stdout)
	return errors.Join(err, s.Close())
}

// lock keeps two commands from saving over each other.
func lock(ctx context.Context, dir string) (func(), error) {
	p := filepath.Join(dir, ".offcut", "lock")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	for {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprint(f, os.Getpid())
			f.Close()
			return func() { os.Remove(p) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		b, _ := os.ReadFile(p)
		if pid, err := strconv.Atoi(string(b)); err == nil && !alive(pid) {
			_ = os.Remove(p)
			continue
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func above(d string) string {
	for {
		if _, err := os.Stat(filepath.Join(d, project.FileName)); err == nil {
			return d
		}
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		d = up
	}
}

func forward(ctx context.Context, url, token string, c cli.Call) error {
	b, _ := json.Marshal(c)
	rq, err := http.NewRequestWithContext(ctx, "POST", url+"/api/cli", bytes.NewReader(b))
	if err != nil {
		return err
	}
	rq.Header.Set("Authorization", "Bearer "+token)
	r, err := http.DefaultClient.Do(rq)
	if err != nil {
		return fmt.Errorf("cannot reach the Offcut app: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		var e struct{ Error string }
		_ = json.NewDecoder(r.Body).Decode(&e)
		return errors.New(e.Error)
	}
	rd := bufio.NewReader(r.Body)
	for {
		line, err := rd.ReadBytes('\n')
		if len(line) > 0 {
			var m struct {
				Out   string
				Code  *int
				Error string
			}
			if json.Unmarshal(line, &m) == nil {
				fmt.Print(m.Out)
				if m.Code != nil {
					if m.Error != "" {
						return errors.New(m.Error)
					}
					return nil
				}
			}
		}
		if err != nil {
			return errors.New("the Offcut app closed before the command finished")
		}
	}
}

func newProject(args []string) error {
	dir := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		dir, args = args[0], args[1:]
	}
	fl := flag.NewFlagSet("new", flag.ContinueOnError)
	size := fl.String("size", "1920x1080", "frame size, such as 1080x1920")
	fps := fl.Float64("fps", 30, "frames per second")
	name := fl.String("name", "", "project name")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if dir == "" {
		return errors.New("usage: offcut new <folder> [--size 1920x1080] [--fps 30]")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	var w, h int
	if n, _ := fmt.Sscanf(*size, "%dx%d", &w, &h); n != 2 || w < 128 || h < 128 || w > 7680 || h > 7680 {
		return fmt.Errorf("%q is not a frame size. Use for example 1920x1080", *size)
	}
	if *fps < 10 || *fps > 120 {
		return errors.New("fps must be between 10 and 120")
	}
	if *name == "" {
		*name = filepath.Base(dir)
	}
	st, err := project.Create(dir, *name, w&^1, h&^1, *fps)
	if err != nil {
		return err
	}
	s := app.Start(st, nil, false)
	fmt.Println("Created", dir)
	return s.Close()
}

func serve(ctx context.Context, args []string) error {
	v, err := server.New(ui())
	if err != nil {
		return err
	}
	defer v.Close()
	if len(args) > 0 {
		if err := v.Open(args[0]); err != nil {
			return err
		}
	}
	fmt.Printf("Offcut is running at\n%s/?token=%s\n", v.URL, v.Token)
	<-ctx.Done()
	return nil
}
