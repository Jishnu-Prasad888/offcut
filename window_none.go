//go:build nogui

package main

import (
	"fmt"
	"os"
)

func window(string) int {
	fmt.Fprintln(os.Stderr, "offcut: this build has no window. Use `offcut serve` and open the address it prints")
	return 1
}
