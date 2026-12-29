//go:build !nogui

package main

import (
	"fmt"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"offcut/internal/app"
	"offcut/internal/server"
)

func window(open string) int {
	v, err := server.New(ui())
	if err != nil {
		fmt.Fprintln(os.Stderr, "offcut:", err)
		return 1
	}
	defer v.Close()
	if open != "" {
		if err := v.Open(open); err != nil {
			fmt.Fprintln(os.Stderr, "offcut:", err)
			return 1
		}
	}
	a := application.New(application.Options{
		Name:        "Offcut",
		Description: "A video editor you can share with an AI agent",
		Assets:      application.AssetOptions{Handler: v.Page(true)},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		OnShutdown:  v.Leave,
	})
	back := application.NewRGB(29, 29, 32)
	if app.LoadSettings().Theme == "light" {
		back = application.NewRGB(255, 255, 255)
	}
	w := a.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Offcut", Width: 1440, Height: 900, MinWidth: 960, MinHeight: 600,
		BackgroundColour: back,
		EnableFileDrop:   true,
		URL:              "/",
	})
	w.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		v.Emit("dropped", e.Context().DroppedFiles())
	})
	v.Native = &server.Native{
		OpenFiles: func() ([]string, error) {
			return a.Dialog.OpenFile().SetTitle("Import media").CanChooseFiles(true).AttachToWindow(w).
				AddFilter("Video, audio and images", "*.mp4;*.mov;*.mkv;*.webm;*.avi;*.m4v;*.mts;*.mpg;*.3gp;*.mp3;*.wav;*.m4a;*.aac;*.flac;*.ogg;*.opus;*.png;*.jpg;*.jpeg;*.webp;*.gif;*.bmp;*.tiff").
				AddFilter("All files", "*").PromptForMultipleSelection()
		},
		OpenFile: func(title, pattern string) (string, error) {
			return a.Dialog.OpenFile().SetTitle(title).CanChooseFiles(true).AttachToWindow(w).AddFilter(pattern, pattern).PromptForSingleSelection()
		},
		OpenFolder: func(title string) (string, error) {
			return a.Dialog.OpenFile().SetTitle(title).CanChooseFiles(false).CanChooseDirectories(true).CanCreateDirectories(true).AttachToWindow(w).PromptForSingleSelection()
		},
		SaveFile: func(name, dir string) (string, error) {
			return a.Dialog.SaveFile().SetFilename(name).SetDirectory(dir).CanCreateDirectories(true).AttachToWindow(w).PromptForSingleSelection()
		},
	}
	if err := a.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "offcut:", err)
		return 1
	}
	return 0
}
