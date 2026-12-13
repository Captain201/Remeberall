package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestHealthzChecksTheDatabase(t *testing.T) {
	a, h := newAccountsApp(t) // signed out, sign-in required: /healthz must still answer
	r := get(h, "/healthz", nil)
	if r.Code != 200 || r.Body.String() != "ok\n" {
		t.Fatalf("healthy: %d %q", r.Code, r.Body.String())
	}
	a.db.Close()
	r = get(h, "/healthz", nil)
	if r.Code != 503 || strings.Contains(r.Body.String(), "ok") {
		t.Fatalf("database gone: %d %q", r.Code, r.Body.String())
	}
}

func TestStructuredLogLines(t *testing.T) {
	fixed := func() time.Time { return time.Date(2026, 12, 13, 4, 3, 30, 0, time.UTC) }
	var buf bytes.Buffer
	w := &logWriter{out: &buf, format: "logfmt", min: logLevelRank["info"], now: fixed}
	w.Write([]byte("[login] failed sign-in from 10.0.0.9\n"))
	w.Write([]byte(`[boot] BAsana says "hi"` + "\n"))
	w.Write([]byte("no component here\n"))
	want := "time=2026-12-13T04:03:30Z level=warn component=login msg=\"failed sign-in from 10.0.0.9\"\n" +
		"time=2026-12-13T04:03:30Z level=info component=boot msg=\"BAsana says \\\"hi\\\"\"\n" +
		"time=2026-12-13T04:03:30Z level=info component=app msg=\"no component here\"\n"
	if buf.String() != want {
		t.Fatalf("logfmt:\n%s\nwant:\n%s", buf.String(), want)
	}

	buf.Reset()
	w = &logWriter{out: &buf, format: "json", min: logLevelRank["warn"], now: fixed}
	w.Write([]byte("[sched] nightly backup done\n")) // info: below the minimum, dropped
	w.Write([]byte("[login] refused while locked out: 10.0.0.9\n"))
	var rec map[string]string
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("json line: %v (%q)", err, buf.String())
	}
	if rec["level"] != "warn" || rec["component"] != "login" || rec["time"] == "" || strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("json record: %v", rec)
	}
}
