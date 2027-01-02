// Offcut is a video editor you can share with an AI agent. One program is the
// app, the command line and the renderer.
package main

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"

	"offcut/internal/project"
	"offcut/internal/scene"
)

//go:embed all:frontend/dist
var dist embed.FS

const version = "0.4.0"

func ui() fs.FS { f, _ := fs.Sub(dist, "frontend/dist"); return f }

func main() {
	args := os.Args[1:]
	open := ""
	if len(args) == 1 { // `offcut my-project` opens it in the window
		if _, err := os.Stat(filepath.Join(args[0], project.FileName)); err == nil {
			open, args = args[0], nil
		} else if filepath.Base(args[0]) == project.FileName {
			open, args = filepath.Dir(args[0]), nil
		}
	}
	if len(args) > 0 {
		code := command(args)
		scene.Close()
		os.Exit(code)
	}
	code := window(open)
	scene.Close()
	os.Exit(code)
}
