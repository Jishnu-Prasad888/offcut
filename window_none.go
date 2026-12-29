//go:build nogui

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"

	"offcut/internal/server"
)

// window opens the editor in the default browser. This build needs nothing
// installed beside it, at the price of not having a window of its own.
func window(open string) int {
	fail := func(err error) int { fmt.Fprintln(os.Stderr, "offcut:", err); return 1 }
	v, err := server.New(ui())
	if err != nil {
		return fail(err)
	}
	defer v.Close()
	if open != "" {
		if err := v.Open(open); err != nil {
			return fail(err)
		}
	}
	url := v.URL + "/?token=" + v.Token
	fmt.Printf("Offcut is open in your browser. If it is not, open this address:\n\n  %s\n\nKeep this running while you edit. Press Ctrl+C here to quit.\n", url)
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		name = "open"
	}
	if c := exec.Command(name, args...); c.Start() == nil {
		go func() { _ = c.Wait() }()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return 0
}
