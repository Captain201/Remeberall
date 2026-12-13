//go:build !linux

package main

import (
	"fmt"
	"os"
)

// Outside Linux (development machines) the password is read as a normal line, with a warning that it echoes.

func stdinIsTerminal() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func readSecret(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, "(the password will be visible as you type) "+prompt)
	return readLine()
}
