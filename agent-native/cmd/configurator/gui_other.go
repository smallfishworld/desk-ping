//go:build !windows

package main

import (
	"fmt"
	"os"
)

func showGUI() {
	fmt.Fprintln(os.Stderr, "The DeskPing configurator GUI is a Windows application; use -help for CLI.")
}
