package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The published test vectors (INTER-APP-NOTIFICATIONS.md section 14.8).
const (
	rPayload = `{"v":1,"typ":"receipt","aud":"quoteregister","iss":"captainstools","iat":1893455940,"exp":1893456000,"jti":"a1b2c3d4e5f60718","receipt":{"event_id":"3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33","state":"read","by":{"id":"7","name":"Noah"},"at":"2029-12-31T23:59:10Z","via":"captainstools","read":1,"recipients":2}}`
	rToken   = `eyJ2IjoxLCJ0eXAiOiJyZWNlaXB0IiwiYXVkIjoicXVvdGVyZWdpc3RlciIsImlzcyI6ImNhcHRhaW5zdG9vbHMiLCJpYXQiOjE4OTM0NTU5NDAsImV4cCI6MTg5MzQ1NjAwMCwianRpIjoiYTFiMmMzZDRlNWY2MDcxOCIsInJlY2VpcHQiOnsiZXZlbnRfaWQiOiIzZjJiOGMxZS02YTRkLTRiN2UtOWMxMC0yZDVlN2E5YjFjMzMiLCJzdGF0ZSI6InJlYWQiLCJieSI6eyJpZCI6IjciLCJuYW1lIjoiTm9haCJ9LCJhdCI6IjIwMjktMTItMzFUMjM6NTk6MTBaIiwidmlhIjoiY2FwdGFpbnN0b29scyIsInJlYWQiOjEsInJlY2lwaWVudHMiOjJ9fQ.fcMLp29275mQzqDzy3wtcKMzFWq1QNXMy8UqSiMY898`
	aPayload = `{"v":1,"typ":"ack","aud":"captainstools","iss":"quoteregister","iat":1893455940,"exp":1893456000,"jti":"7e6d5c4b3a291807","ack":{"ref":{"kind":"quote","id":"Q-1042"},"by":{"id":"7"},"at":"2029-12-31T23:59:20Z"}}`
	aToken   = `eyJ2IjoxLCJ0eXAiOiJhY2siLCJhdWQiOiJjYXB0YWluc3Rvb2xzIiwiaXNzIjoicXVvdGVyZWdpc3RlciIsImlhdCI6MTg5MzQ1NTk0MCwiZXhwIjoxODkzNDU2MDAwLCJqdGkiOiI3ZTZkNWM0YjNhMjkxODA3IiwiYWNrIjp7InJlZiI6eyJraW5kIjoicXVvdGUiLCJpZCI6IlEtMTA0MiJ9LCJieSI6eyJpZCI6IjcifSwiYXQiOiIyMDI5LTEyLTMxVDIzOjU5OjIwWiJ9fQ.8LoaL4EM5sLpyJBxhwAKGrEtlsuvZplnouwn0uwVLSk`
)

func TestReceiptAndAckVectors(t *testing.T) {
	if got := sign([]byte(vSecret), rPayload); got != rToken {
		t.Fatalf("receipt signature mismatch:\n got %s\nwant %s", got, rToken)
	}
	if got := sign([]byte(vSecret), aPayload); got != aToken {
		t.Fatalf("ack signature mismatch:\n got %s\nwant %s", got, aToken)
	}
}

func TestVerifyReceipt(t *testing.T) {
	sec := []byte(vSecret)
	now := time.Unix(1893455950, 0) // inside the vector's lifetime
	r, err := VerifyReceipt(sec, "quoteregister", rToken, now, NewJTIStore())
	if err != nil || r.EventID != "3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33" || r.By.ID != "7" || r.State != "read" {
		t.Fatalf("vector should verify: %v %+v", err, r)
	}
	for name, f := range map[string]func() error{
		"wrong secret": func() error { _, e := VerifyReceipt([]byte("nope"), "quoteregister", rToken, now, nil); return e },
		"wrong app":    func() error { _, e := VerifyReceipt(sec, "rackbuilder", rToken, now, nil); return e },
		"expired": func() error {
			_, e := VerifyReceipt(sec, "quoteregister", rToken, time.Unix(1893456100, 0), nil)
			return e
		},
		"too far out": func() error {
			_, e := VerifyReceipt(sec, "quoteregister", rToken, time.Unix(1893455000, 0), nil)
			return e
		},
		"wrong typ": func() error { _, e := VerifyReceipt(sec, "quoteregister", aToken, now, nil); return e },
	} {
		if f() == nil {
			t.Errorf("%s: should be refused", name)
		}
	}
	jti := NewJTIStore()
	if _, err := VerifyReceipt(sec, "quoteregister", rToken, now, jti); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyReceipt(sec, "quoteregister", rToken, now, jti); err == nil {
		t.Error("a replayed receipt must be refused")
	}
}

func TestAckAndStatusRoundTrip(t *testing.T) {
	var gotTyp, gotPath string
	var gotAck map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		tok := r.PostForm.Get("t")
		i := strings.LastIndex(tok, ".")
		raw := mustDecode(t, tok[:i])
		if tok != sign([]byte(vSecret), raw) {
			w.WriteHeader(401)
			return
		}
		var p map[string]any
		_ = json.Unmarshal([]byte(raw), &p)
		gotTyp, _ = p["typ"].(string)
		gotPath = r.URL.Path
		gotAck, _ = p["ack"].(map[string]any)
		if gotTyp == "ack" {
			_, _ = w.Write([]byte(`{"ok":true,"status":"marked","marked":1,"events":["evt-12345678"]}`))
		} else {
			_, _ = w.Write([]byte(`{"ok":true,"events":[{"id":"evt-12345678","state":"read","recipients":1,"read":1}]}`))
		}
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL + "/api/v1/notify", Secret: vSecret, App: "quoteregister"}
	o, res, st, err := c.Ack(context.Background(), AckRequest{Ref: &Ref{Kind: "quote", ID: "Q-1042"}, ByID: "7"})
	if err != nil || o != Delivered || st != 200 || res.Status != "marked" || len(res.Events) != 1 {
		t.Fatalf("ack: %v %v %d %+v", err, o, st, res)
	}
	if gotTyp != "ack" || gotPath != "/api/v1/notify/ack" || gotAck["by"].(map[string]any)["id"] != "7" {
		t.Fatalf("ack request wrong: %s %s %v", gotTyp, gotPath, gotAck)
	}
	o, evs, _, err := c.Status(context.Background(), []string{"evt-12345678"})
	if err != nil || o != Delivered || len(evs) != 1 || evs[0].State != "read" || gotPath != "/api/v1/notify/status" {
		t.Fatalf("status: %v %v %+v", err, o, evs)
	}
}

func TestAckGuard(t *testing.T) {
	g := NewAckGuard(time.Hour)
	now := time.Now()
	if !g.Allow("7", "quote", "Q-1", now) || g.Allow("7", "quote", "Q-1", now.Add(time.Minute)) {
		t.Fatal("the second ack inside the window must be refused")
	}
	if !g.Allow("8", "quote", "Q-1", now) || !g.Allow("7", "quote", "Q-2", now) || !g.Allow("7", "quote", "Q-1", now.Add(2*time.Hour)) {
		t.Fatal("other people, other items and later times must be allowed")
	}
}
