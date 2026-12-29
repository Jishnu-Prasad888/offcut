package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"offcut/internal/app"
	"offcut/internal/tools"
)

// setup shows what this computer still needs, or downloads one part of it.
func setup(ctx context.Context, args []string) error {
	if len(args) == 0 {
		say := func(name string, s tools.Status, why string) {
			switch {
			case s.Source == "system":
				fmt.Printf("  %-9s ready (already on this computer)\n", name)
			case s.Ready:
				fmt.Printf("  %-9s ready\n", name)
			case s.Available:
				fmt.Printf("  %-9s missing. %s. Run `offcut setup %s` to download it (%d MB)\n", name, why, s.ID, s.Size/1e6)
			default:
				fmt.Printf("  %-9s missing. %s\n", name, why)
			}
		}
		say("ffmpeg", tools.Get("ffmpeg"), "Needed to read and export video")
		say("captions", tools.Get("captions"), "Needed to caption what is said")
		for _, a := range []string{"claude", "codex"} {
			fmt.Printf("  %-9s %s\n", a, map[string]string{"missing": "not installed", "in": "ready", "out": "installed, but not signed in", "unknown": "installed"}[app.SignedIn(ctx, a)])
		}
		return nil
	}
	for _, id := range args {
		if s := tools.Get(id); s.Ready {
			fmt.Printf("%s is already set up\n", id)
			continue
		}
		err := tools.Install(ctx, id, func(s tools.Status) {
			if s.Busy {
				fmt.Printf("\r%s: %3.0f%%", id, s.Progress*100)
			}
		})
		fmt.Println()
		if err != nil {
			return err
		}
		fmt.Printf("%s is ready\n", id)
	}
	return nil
}

func sampleProject(ctx context.Context, args []string) error {
	root := "."
	if len(args) > 1 {
		return errors.New("usage: offcut sample [folder]")
	}
	if len(args) == 1 {
		root = args[0]
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	st, err := app.Sample(ctx, root)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Created", st.Dir)
	return st.Close()
}
