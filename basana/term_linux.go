//go:build linux

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"unsafe"
)

// Reading a password without echo using only the standard library: switch the terminal's ECHO flag off with
// the TCGETS/TCSETS ioctls, read a line, and switch it back (also on Ctrl+C).

func termios(fd uintptr, req uintptr, t *syscall.Termios) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(t))); e != 0 {
		return e
	}
	return nil
}

func stdinIsTerminal() bool {
	var t syscall.Termios
	return termios(os.Stdin.Fd(), syscall.TCGETS, &t) == nil
}

func readSecret(prompt string) (string, error) {
	fd := os.Stdin.Fd()
	var old syscall.Termios
	if err := termios(fd, syscall.TCGETS, &old); err != nil {
		return "", err
	}
	quiet := old
	quiet.Lflag &^= syscall.ECHO
	quiet.Lflag |= syscall.ICANON | syscall.ISIG
	if err := termios(fd, syscall.TCSETS, &quiet); err != nil {
		return "", err
	}
	restore := func() { termios(fd, syscall.TCSETS, &old) }
	defer restore()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		if _, ok := <-sig; ok {
			restore()
			fmt.Fprintln(os.Stderr)
			os.Exit(130)
		}
	}()

	fmt.Fprint(os.Stderr, prompt)
	line, err := readLine()
	fmt.Fprintln(os.Stderr)
	return line, err
}
