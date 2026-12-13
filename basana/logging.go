package main

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Structured logs on stdout. The code keeps writing `log.Printf("[component] message")`; this writer turns each
// line into one record:
//
//	LOG_FORMAT=logfmt (default)  time=2026-12-13T04:03:30Z level=info component=boot msg="BAsana 0.19.0 ..."
//	LOG_FORMAT=json              {"time":"...","level":"info","component":"boot","msg":"..."}
//	LOG_FORMAT=plain             the old style: 2026/12/13 14:03:30 [boot] BAsana 0.19.0 ...
//
// The level is inferred from the message (errors and failures are "error", refusals and lock-outs "warn").
// LOG_LEVEL (debug, info, warn, error) drops records below it. Passwords, tokens and cookies are never passed
// to the logger in the first place (see the [login] and [sso] call sites).

type logWriter struct {
	mu     sync.Mutex
	out    io.Writer
	format string
	min    int
	now    func() time.Time
}

var logLevelRank = map[string]int{"debug": 0, "info": 1, "warn": 2, "error": 3}

// setupLogging is called first thing in main, before the configuration is read, so even a configuration
// error is a structured record.
func setupLogging() {
	format := strings.ToLower(strings.TrimSpace(os.Getenv("LOG_FORMAT")))
	switch format {
	case "", "logfmt":
		format = "logfmt"
	case "json", "plain":
	default:
		format = "logfmt"
		defer log.Printf("[boot] LOG_FORMAT %q is not logfmt, json or plain; using logfmt", os.Getenv("LOG_FORMAT"))
	}
	min, ok := logLevelRank[strings.ToLower(strings.TrimSpace(os.Getenv("LOG_LEVEL")))]
	if !ok {
		min = logLevelRank["info"]
	}
	if format == "plain" {
		log.SetFlags(log.LstdFlags | log.Lmsgprefix)
		log.SetOutput(&logWriter{out: os.Stdout, format: format, min: min, now: time.Now})
		return
	}
	log.SetFlags(0)
	log.SetOutput(&logWriter{out: os.Stdout, format: format, min: min, now: time.Now})
}

func (w *logWriter) Write(p []byte) (int, error) {
	line := strings.TrimRight(string(p), "\n")
	level := inferLevel(line)
	if logLevelRank[level] < w.min {
		return len(p), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.format == "plain" {
		_, err := io.WriteString(w.out, line+"\n")
		return len(p), err
	}
	component, msg := "app", line
	if strings.HasPrefix(line, "[") {
		if i := strings.Index(line, "] "); i > 1 && i < 24 && !strings.ContainsAny(line[1:i], " =\"") {
			component, msg = line[1:i], line[i+2:]
		}
	}
	ts := w.now().UTC().Format(time.RFC3339)
	var out string
	if w.format == "json" {
		b, _ := json.Marshal(map[string]string{"time": ts, "level": level, "component": component, "msg": msg})
		out = string(b) + "\n"
	} else {
		out = "time=" + ts + " level=" + level + " component=" + component + " msg=" + strconv.Quote(msg) + "\n"
	}
	_, err := io.WriteString(w.out, out)
	return len(p), err
}

func inferLevel(line string) string {
	l := strings.ToLower(line)
	if strings.Contains(l, "failed sign-in") { // someone mistyping a password is not a server error
		return "warn"
	}
	for _, k := range []string{"error", "failed", "cannot", "could not", "panic", "problem"} {
		if strings.Contains(l, k) {
			return "error"
		}
	}
	for _, k := range []string{"refused", "locked out", "ignored", "warning", "retry"} {
		if strings.Contains(l, k) {
			return "warn"
		}
	}
	return "info"
}
