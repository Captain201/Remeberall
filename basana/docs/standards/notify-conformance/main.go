// notify-conformance checks an app's notification sending, and a Captain's Tools
// receiver, against INTER-APP-NOTIFICATIONS.md (contract v1).
//
//	go run . -offline
//	    Signing self-test only. No network. Run this first.
//
//	SSO_SECRET=<secret> go run . -url http://localhost:3000/api/v1/notify -app quoteregister -cap low
//	    Live checks against a Captain's Tools (or the reference receiver), including the
//	    ack and status endpoints of read status sync (section 14).
//
//	    Add  -ack-user <captains tools user id>  (needs -cap medium or high) to also check that an
//	    ack really marks a notification read. That sends one Medium event to that test user, which
//	    creates a real in-app entry and desktop alert for them.
//
//	SSO_SECRET=<secret> go run . -receipt-url http://localhost:3001/ct/receipt -app quoteregister -receipt-event <event id>
//	    Checks an APP's receipt endpoint, acting as Captain's Tools. -receipt-event is an event id the
//	    app has sent; leave it out to skip the checks that need a known event.
//
// Standard library only. Go 1.21 or newer.
package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Test vectors. The secret is used as literal text, never decoded.
const (
	testSecret = "test-secret-0123456789abcdef-test-secret"

	// From SSO-CLIENT-SPEC.md section 3 (proves your HMAC and base64url are right).
	loginPayload = `{"v":1,"typ":"login","aud":"rackbuilder","sub":"7","name":"Noah","role":"Manager","access":"editor","email":"noah@example.com","exp":1893456000,"jti":"f3a9c1d2e4b50617"}`
	loginToken   = `eyJ2IjoxLCJ0eXAiOiJsb2dpbiIsImF1ZCI6InJhY2tidWlsZGVyIiwic3ViIjoiNyIsIm5hbWUiOiJOb2FoIiwicm9sZSI6Ik1hbmFnZXIiLCJhY2Nlc3MiOiJlZGl0b3IiLCJlbWFpbCI6Im5vYWhAZXhhbXBsZS5jb20iLCJleHAiOjE4OTM0NTYwMDAsImp0aSI6ImYzYTljMWQyZTRiNTA2MTcifQ.LRRXDNt_iEcBXliPY6sjaKPamiNkOPixvm4hRj0VcsA`

	// From INTER-APP-NOTIFICATIONS.md section 4.
	notifyPayload = `{"v":1,"typ":"notify","aud":"captainstools","iss":"quoteregister","iat":1893455940,"exp":1893456000,"jti":"5d4c3b2a19080716","event":{"id":"3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33","type":"quote.sent","level":"high","title":"Quote sent: Smith Street fit-out","message":"Quote Q-1042 was marked as sent to the client.","to":{"roles":["project-manager"],"users":["7"]},"link":"/quotes/Q-1042","at":"2029-12-31T23:58:30Z","actor":{"id":"7","name":"Noah"},"ref":{"kind":"quote","id":"Q-1042","label":"Smith Street fit-out"}}}`
	// From INTER-APP-NOTIFICATIONS.md section 14.8.
	receiptPayload = `{"v":1,"typ":"receipt","aud":"quoteregister","iss":"captainstools","iat":1893455940,"exp":1893456000,"jti":"a1b2c3d4e5f60718","receipt":{"event_id":"3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33","state":"read","by":{"id":"7","name":"Noah"},"at":"2029-12-31T23:59:10Z","via":"captainstools","read":1,"recipients":2}}`
	receiptToken   = `eyJ2IjoxLCJ0eXAiOiJyZWNlaXB0IiwiYXVkIjoicXVvdGVyZWdpc3RlciIsImlzcyI6ImNhcHRhaW5zdG9vbHMiLCJpYXQiOjE4OTM0NTU5NDAsImV4cCI6MTg5MzQ1NjAwMCwianRpIjoiYTFiMmMzZDRlNWY2MDcxOCIsInJlY2VpcHQiOnsiZXZlbnRfaWQiOiIzZjJiOGMxZS02YTRkLTRiN2UtOWMxMC0yZDVlN2E5YjFjMzMiLCJzdGF0ZSI6InJlYWQiLCJieSI6eyJpZCI6IjciLCJuYW1lIjoiTm9haCJ9LCJhdCI6IjIwMjktMTItMzFUMjM6NTk6MTBaIiwidmlhIjoiY2FwdGFpbnN0b29scyIsInJlYWQiOjEsInJlY2lwaWVudHMiOjJ9fQ.fcMLp29275mQzqDzy3wtcKMzFWq1QNXMy8UqSiMY898`
	ackPayload     = `{"v":1,"typ":"ack","aud":"captainstools","iss":"quoteregister","iat":1893455940,"exp":1893456000,"jti":"7e6d5c4b3a291807","ack":{"ref":{"kind":"quote","id":"Q-1042"},"by":{"id":"7"},"at":"2029-12-31T23:59:20Z"}}`
	ackToken       = `eyJ2IjoxLCJ0eXAiOiJhY2siLCJhdWQiOiJjYXB0YWluc3Rvb2xzIiwiaXNzIjoicXVvdGVyZWdpc3RlciIsImlhdCI6MTg5MzQ1NTk0MCwiZXhwIjoxODkzNDU2MDAwLCJqdGkiOiI3ZTZkNWM0YjNhMjkxODA3IiwiYWNrIjp7InJlZiI6eyJraW5kIjoicXVvdGUiLCJpZCI6IlEtMTA0MiJ9LCJieSI6eyJpZCI6IjcifSwiYXQiOiIyMDI5LTEyLTMxVDIzOjU5OjIwWiJ9fQ.8LoaL4EM5sLpyJBxhwAKGrEtlsuvZplnouwn0uwVLSk`

	notifyToken = `eyJ2IjoxLCJ0eXAiOiJub3RpZnkiLCJhdWQiOiJjYXB0YWluc3Rvb2xzIiwiaXNzIjoicXVvdGVyZWdpc3RlciIsImlhdCI6MTg5MzQ1NTk0MCwiZXhwIjoxODkzNDU2MDAwLCJqdGkiOiI1ZDRjM2IyYTE5MDgwNzE2IiwiZXZlbnQiOnsiaWQiOiIzZjJiOGMxZS02YTRkLTRiN2UtOWMxMC0yZDVlN2E5YjFjMzMiLCJ0eXBlIjoicXVvdGUuc2VudCIsImxldmVsIjoiaGlnaCIsInRpdGxlIjoiUXVvdGUgc2VudDogU21pdGggU3RyZWV0IGZpdC1vdXQiLCJtZXNzYWdlIjoiUXVvdGUgUS0xMDQyIHdhcyBtYXJrZWQgYXMgc2VudCB0byB0aGUgY2xpZW50LiIsInRvIjp7InJvbGVzIjpbInByb2plY3QtbWFuYWdlciJdLCJ1c2VycyI6WyI3Il19LCJsaW5rIjoiL3F1b3Rlcy9RLTEwNDIiLCJhdCI6IjIwMjktMTItMzFUMjM6NTg6MzBaIiwiYWN0b3IiOnsiaWQiOiI3IiwibmFtZSI6Ik5vYWgifSwicmVmIjp7ImtpbmQiOiJxdW90ZSIsImlkIjoiUS0xMDQyIiwibGFiZWwiOiJTbWl0aCBTdHJlZXQgZml0LW91dCJ9fX0._aui3T0PYyz42TaBb5gPQ2OQuGhAKhxvcvqA4js8-kw`
)

var levels = []string{"low", "medium", "high"}

// ---- Signing (copy these two functions into your app) -----------------------

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// signString returns base64url(payload) + "." + base64url(HMAC-SHA256(secret, base64url(payload))).
// The signature covers the ENCODED payload string, not the decoded JSON.
func signString(secret []byte, payload string) string {
	p := b64u([]byte(payload))
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	return p + "." + b64u(m.Sum(nil))
}

// ---- Helpers ----------------------------------------------------------------

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// verify checks the signature only, and returns the decoded payload.
func verify(secret []byte, token string) (map[string]any, error) {
	i := strings.LastIndex(token, ".")
	if i < 1 {
		return nil, errors.New("no signature")
	}
	p, s := token[:i], token[i+1:]
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	got, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil || !hmac.Equal(got, m.Sum(nil)) {
		return nil, errors.New("bad signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p, "="))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type tokOpts struct {
	typ, aud, iss string
	iat, exp      int64
	jti           string
	secret        []byte
	extra         map[string]any
}

func mint(secret []byte, ev map[string]any, o tokOpts) string {
	p := map[string]any{"v": 1, "typ": o.typ, "aud": o.aud, "iss": o.iss, "iat": o.iat, "exp": o.exp, "jti": o.jti, "event": ev}
	for k, v := range o.extra {
		p[k] = v
	}
	raw, _ := json.Marshal(p)
	return signString(secret, string(raw))
}

// mintKey is like mint, but the body object sits under any key ("receipt", "ack", "status").
func mintKey(secret []byte, key string, body map[string]any, o tokOpts) string {
	p := map[string]any{"v": 1, "typ": o.typ, "aud": o.aud, "iss": o.iss, "iat": o.iat, "exp": o.exp, "jti": o.jti, key: body}
	for k, v := range o.extra {
		p[k] = v
	}
	raw, _ := json.Marshal(p)
	return signString(secret, string(raw))
}

func newEvent(level string) map[string]any {
	return map[string]any{
		"id":      newID(),
		"type":    "conformance.test",
		"level":   level,
		"title":   "Conformance test",
		"message": "Automated conformance check. No action needed.",
		"meta":    map[string]any{"conformance": true},
	}
}

func post(endpoint, token string) (int, map[string]any, error) {
	form := url.Values{"t": {token}}
	req, err := http.NewRequest("POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return resp.StatusCode, m, nil
}

// ---- Offline self-test ------------------------------------------------------

func selfTest() bool {
	ok := true
	check := func(name string, pass bool) {
		if pass {
			fmt.Printf("PASS  %s\n", name)
		} else {
			ok = false
			fmt.Printf("FAIL  %s\n", name)
		}
	}
	sec := []byte(testSecret)
	check("SSO login vector: signature matches the spec", signString(sec, loginPayload) == loginToken)
	check("notify vector: signature matches the contract", signString(sec, notifyPayload) == notifyToken)
	p, err := verify(sec, notifyToken)
	check("notify vector: verifies and has typ=notify, aud=captainstools", err == nil && p["typ"] == "notify" && p["aud"] == "captainstools")
	_, err = verify([]byte("some-other-secret"), notifyToken)
	check("notify vector: rejected with the wrong secret", err != nil)
	check("receipt vector: signature matches the contract", signString(sec, receiptPayload) == receiptToken)
	p, err = verify(sec, receiptToken)
	check("receipt vector: verifies and has typ=receipt, iss=captainstools", err == nil && p["typ"] == "receipt" && p["iss"] == "captainstools")
	check("ack vector: signature matches the contract", signString(sec, ackPayload) == ackToken)
	p, err = verify(sec, ackToken)
	check("ack vector: verifies and has typ=ack, aud=captainstools", err == nil && p["typ"] == "ack" && p["aud"] == "captainstools")
	return ok
}

// ---- Live checks ------------------------------------------------------------

type runner struct {
	endpoint   string
	secret     []byte
	app        string
	pass, fail int
}

func (r *runner) report(name string, ok bool, detail string) {
	if ok {
		r.pass++
		fmt.Printf("PASS  %s\n", name)
	} else {
		r.fail++
		fmt.Printf("FAIL  %s  (%s)\n", name, detail)
	}
}

func (r *runner) tok(ev map[string]any, mod func(*tokOpts)) string {
	now := time.Now().Unix()
	o := tokOpts{typ: "notify", aud: "captainstools", iss: r.app, iat: now, exp: now + 60, jti: randHex(8)}
	if mod != nil {
		mod(&o)
	}
	sec := r.secret
	if o.secret != nil {
		sec = o.secret
	}
	return mint(sec, ev, o)
}

func (r *runner) send(token string) (int, map[string]any) {
	st, body, err := post(r.endpoint, token)
	if err != nil {
		fmt.Printf("ERROR could not reach %s: %v\n", r.endpoint, err)
		os.Exit(2)
	}
	return st, body
}

func (r *runner) expectStatus(name string, token string, want int) {
	st, body := r.send(token)
	r.report(name, st == want, fmt.Sprintf("want HTTP %d, got %d, body %v", want, st, body))
}

func (r *runner) live(capLevel string) {
	// Accepted, and duplicates are not a second event.
	ev := newEvent("low")
	st, body := r.send(r.tok(ev, nil))
	r.report("a valid low-level event is accepted", st == 200 && body["ok"] == true && body["status"] == "accepted", fmt.Sprintf("HTTP %d, body %v", st, body))
	st, body = r.send(r.tok(ev, nil))
	r.report("the same event id sent again (new token) is a duplicate", st == 200 && body["status"] == "duplicate", fmt.Sprintf("HTTP %d, body %v", st, body))

	// Unknown fields are ignored, never rejected.
	ev2 := newEvent("low")
	ev2["future_field"] = "ignored"
	st, body = r.send(r.tok(ev2, func(o *tokOpts) { o.extra = map[string]any{"future_envelope_field": 1} }))
	r.report("unknown event and envelope fields are ignored", st == 200, fmt.Sprintf("HTTP %d, body %v", st, body))

	// Token checks: every one must be refused with 401.
	t := r.tok(newEvent("low"), nil)
	st1, _ := r.send(t)
	st2, _ := r.send(t)
	r.report("a replayed token is refused", st1 == 200 && st2 == 401, fmt.Sprintf("first HTTP %d, second HTTP %d", st1, st2))

	a, b := r.tok(newEvent("low"), nil), r.tok(newEvent("low"), nil)
	altered := strings.SplitN(b, ".", 2)[0] + "." + a[strings.LastIndex(a, ".")+1:]
	r.expectStatus("a token signed with the wrong secret is refused", r.tok(newEvent("low"), func(o *tokOpts) { o.secret = []byte("not-the-shared-secret") }), 401)
	r.expectStatus("a token whose payload was altered after signing is refused", altered, 401)
	r.expectStatus("a login token cannot be used to send a notification (typ)", r.tok(newEvent("low"), func(o *tokOpts) { o.typ = "login" }), 401)
	r.expectStatus("a token for another audience is refused (aud)", r.tok(newEvent("low"), func(o *tokOpts) { o.aud = "rackbuilder" }), 401)
	r.expectStatus("a token from an unregistered app is refused (iss)", r.tok(newEvent("low"), func(o *tokOpts) { o.iss = "conformance-unknown-app" }), 401)
	r.expectStatus("an expired token is refused", r.tok(newEvent("low"), func(o *tokOpts) { o.iat = time.Now().Unix() - 200; o.exp = time.Now().Unix() - 120 }), 401)
	r.expectStatus("a token that lives too long is refused (exp > now + 600)", r.tok(newEvent("low"), func(o *tokOpts) { o.exp = time.Now().Unix() + 3600 }), 401)

	// Event validation: every one must be refused with 400.
	bad := func(name string, mut func(map[string]any)) {
		e := newEvent("low")
		mut(e)
		r.expectStatus(name, r.tok(e, nil), 400)
	}
	bad("a missing title is refused", func(e map[string]any) { delete(e, "title") })
	bad("an unknown level is refused", func(e map[string]any) { e["level"] = "urgent" })
	bad("a level in capitals is refused", func(e map[string]any) { e["level"] = "HIGH" })
	bad("an invalid event type is refused", func(e map[string]any) { e["type"] = "Bad Type" })
	bad("a too-short event id is refused", func(e map[string]any) { e["id"] = "abc" })
	bad("an absolute link is refused", func(e map[string]any) { e["link"] = "https://example.com/phish" })
	bad("a protocol-relative link is refused", func(e map[string]any) { e["link"] = "//example.com/phish" })
	bad("a message over 500 characters is refused", func(e map[string]any) { e["message"] = strings.Repeat("x", 501) })
	bad("a title over 100 characters is refused", func(e map[string]any) { e["title"] = strings.Repeat("x", 101) })

	// Level cap. Only runs at cap "low", so the test event is downgraded to log-only
	// and never produces a desktop alert or an email.
	if capLevel == "low" {
		st, body = r.send(r.tok(newEvent("medium"), nil))
		r.report("a medium event from a low-capped app is accepted but downgraded to low",
			st == 200 && body["downgraded"] == true && body["effective_level"] == "low", fmt.Sprintf("HTTP %d, body %v", st, body))
	} else {
		fmt.Println("SKIP  level cap check (only run when the app's cap is low, so no real alerts are triggered)")
	}
}

// ---- Read status sync: ack and status (section 14.4 and 14.5) ----------------

func (r *runner) call(endpoint, token string) (int, map[string]any) {
	st, body, err := post(endpoint, token)
	if err != nil {
		fmt.Printf("ERROR could not reach %s: %v\n", endpoint, err)
		os.Exit(2)
	}
	return st, body
}

func (r *runner) ackTok(body map[string]any, mod func(*tokOpts)) string {
	now := time.Now().Unix()
	o := tokOpts{typ: "ack", aud: "captainstools", iss: r.app, iat: now, exp: now + 60, jti: randHex(8)}
	if mod != nil {
		mod(&o)
	}
	sec := r.secret
	if o.secret != nil {
		sec = o.secret
	}
	return mintKey(sec, "ack", body, o)
}

func (r *runner) statusTok(ids []any, mod func(*tokOpts)) string {
	now := time.Now().Unix()
	o := tokOpts{typ: "status", aud: "captainstools", iss: r.app, iat: now, exp: now + 60, jti: randHex(8)}
	if mod != nil {
		mod(&o)
	}
	return mintKey(r.secret, "status", map[string]any{"events": ids}, o)
}

func (r *runner) liveAck(capLevel, ackUser string) {
	ackURL, statusURL := r.endpoint+"/ack", r.endpoint+"/status"
	user := "conformance-user"
	if ackUser != "" {
		user = ackUser
	}
	chk := func(name string, st int, body map[string]any, wantSt int, field, want string) {
		got, _ := body[field].(string)
		r.report(name, st == wantSt && (field == "" || got == want), fmt.Sprintf("want HTTP %d %s=%q, got HTTP %d body %v", wantSt, field, want, st, body))
	}

	// A log-only (low) event has no in-app entry, so acking it finds nothing. That is not an error.
	lowEv := newEvent("low")
	lowEv["ref"] = map[string]any{"kind": "conformance", "id": "C-" + randHex(4)}
	r.send(r.tok(lowEv, nil))
	ref := lowEv["ref"].(map[string]any)
	st, body := r.call(ackURL, r.ackTok(map[string]any{"ref": map[string]any{"kind": ref["kind"], "id": ref["id"]}, "by": map[string]any{"id": user}}, nil))
	chk("ack: a log-only event has no read state (200 not_found)", st, body, 200, "status", "not_found")
	st, body = r.call(ackURL, r.ackTok(map[string]any{"ref": map[string]any{"kind": "conformance", "id": "C-none-" + randHex(4)}, "by": map[string]any{"id": user}}, nil))
	chk("ack: an unknown ref is not an error (200 not_found)", st, body, 200, "status", "not_found")
	st, body = r.call(ackURL, r.ackTok(map[string]any{"by": map[string]any{"id": user}}, nil))
	chk("ack: neither ref nor event_id is refused (400)", st, body, 400, "", "")
	st, body = r.call(ackURL, r.ackTok(map[string]any{"ref": ref}, nil))
	chk("ack: a missing by is refused (400)", st, body, 400, "", "")
	ok := map[string]any{"ref": ref, "by": map[string]any{"id": user}}
	st, body = r.call(ackURL, r.ackTok(ok, func(o *tokOpts) { o.typ = "notify" }))
	chk("ack: a notify token cannot be used as an ack (typ, 401)", st, body, 401, "", "")
	st, body = r.call(ackURL, r.ackTok(ok, func(o *tokOpts) { o.aud = "rackbuilder" }))
	chk("ack: a token for another audience is refused (401)", st, body, 401, "", "")
	st, body = r.call(ackURL, r.ackTok(ok, func(o *tokOpts) { o.secret = []byte("not-the-shared-secret") }))
	chk("ack: a token signed with the wrong secret is refused (401)", st, body, 401, "", "")
	t := r.ackTok(ok, nil)
	s1, _ := r.call(ackURL, t)
	s2, _ := r.call(ackURL, t)
	r.report("ack: a replayed token is refused", s1 == 200 && s2 == 401, fmt.Sprintf("first HTTP %d, second HTTP %d", s1, s2))

	// Status.
	st, body = r.call(statusURL, r.statusTok([]any{lowEv["id"], "conformance-unknown-" + randHex(4)}, nil))
	evs, _ := body["events"].([]any)
	good := st == 200 && len(evs) == 2
	if good {
		a, _ := evs[0].(map[string]any)
		b, _ := evs[1].(map[string]any)
		good = a["state"] == "no_inbox" && b["state"] == "unknown"
	}
	r.report("status: a log-only event is no_inbox and an unknown id is unknown", good, fmt.Sprintf("HTTP %d, body %v", st, body))
	st, body = r.call(statusURL, r.statusTok([]any{}, nil))
	chk("status: an empty list is refused (400)", st, body, 400, "", "")
	many := make([]any, 101)
	for i := range many {
		many[i] = fmt.Sprintf("conformance-%04d-id", i)
	}
	st, body = r.call(statusURL, r.statusTok(many, nil))
	chk("status: more than 100 ids is refused (400)", st, body, 400, "", "")
	st, body = r.call(statusURL, r.statusTok([]any{"conformance-id-0001"}, func(o *tokOpts) { o.typ = "ack" }))
	chk("status: an ack token cannot be used as a status query (typ, 401)", st, body, 401, "", "")

	// The real thing: needs an in-app entry, so it needs a Medium event and a real test user.
	if ackUser == "" || capLevel == "low" {
		fmt.Println("SKIP  ack marks a real notification read (needs -ack-user and -cap medium or high: it creates a real in-app entry and alert for that user)")
		return
	}
	ev := newEvent("medium")
	ev["to"] = map[string]any{"users": []any{ackUser}}
	ev["ref"] = map[string]any{"kind": "conformance", "id": "C-" + randHex(4)}
	r.send(r.tok(ev, nil))
	e2 := ev["ref"].(map[string]any)
	real := map[string]any{"ref": e2, "by": map[string]any{"id": ackUser}}
	st, body = r.call(ackURL, r.ackTok(real, nil))
	evl, _ := body["events"].([]any)
	r.report("ack: opening the item marks the person's notification read (marked, with the event id)", st == 200 && body["status"] == "marked" && len(evl) == 1 && evl[0] == ev["id"], fmt.Sprintf("HTTP %d, body %v", st, body))
	st, body = r.call(ackURL, r.ackTok(real, nil))
	chk("ack: acking again changes nothing (already_read)", st, body, 200, "status", "already_read")
	st, body = r.call(ackURL, r.ackTok(map[string]any{"ref": e2, "by": map[string]any{"id": "conformance-nobody"}}, nil))
	chk("ack: a person who was not notified finds nothing (not_found)", st, body, 200, "status", "not_found")
	st, body = r.call(statusURL, r.statusTok([]any{ev["id"]}, nil))
	evs, _ = body["events"].([]any)
	good = false
	if st == 200 && len(evs) == 1 {
		a, _ := evs[0].(map[string]any)
		good = a["state"] == "read"
	}
	r.report("status: the event now reads as read", good, fmt.Sprintf("HTTP %d, body %v", st, body))

	// Ack by event id: what an app's own bell uses (section 14.10).
	ev3 := newEvent("medium")
	ev3["to"] = map[string]any{"users": []any{ackUser}}
	r.send(r.tok(ev3, nil))
	byEvent := map[string]any{"event_id": ev3["id"], "by": map[string]any{"id": ackUser}}
	st, body = r.call(ackURL, r.ackTok(byEvent, nil))
	evl, _ = body["events"].([]any)
	r.report("ack by event_id marks that one event read (the bell path)", st == 200 && body["status"] == "marked" && len(evl) == 1 && evl[0] == ev3["id"], fmt.Sprintf("HTTP %d, body %v", st, body))
	st, body = r.call(ackURL, r.ackTok(byEvent, nil))
	chk("ack by event_id again changes nothing (already_read)", st, body, 200, "status", "already_read")
	st, body = r.call(ackURL, r.ackTok(map[string]any{"event_id": ev3["id"], "by": map[string]any{"id": "conformance-nobody"}}, nil))
	chk("ack by event_id for a person who was not notified finds nothing (not_found)", st, body, 200, "status", "not_found")
}

// ---- Receipt endpoint of an app: we act as Captain's Tools (section 14.3) ----

func (r *runner) rcptTok(body map[string]any, mod func(*tokOpts)) string {
	now := time.Now().Unix()
	o := tokOpts{typ: "receipt", aud: r.app, iss: "captainstools", iat: now, exp: now + 60, jti: randHex(8)}
	if mod != nil {
		mod(&o)
	}
	sec := r.secret
	if o.secret != nil {
		sec = o.secret
	}
	return mintKey(sec, "receipt", body, o)
}

func rcptBody(eventID, user string) map[string]any {
	return map[string]any{"event_id": eventID, "state": "read", "by": map[string]any{"id": user, "name": "Conformance"},
		"at": time.Now().UTC().Format(time.RFC3339), "via": "captainstools", "recipients": 1, "read": 1}
}

func (r *runner) receipt(knownEvent string) {
	user := "conformance-user"
	want := func(name, token string, st int, status string) {
		got, body := r.send(token)
		s, _ := body["status"].(string)
		r.report(name, got == st && (status == "" || s == status), fmt.Sprintf("want HTTP %d status=%q, got HTTP %d body %v", st, status, got, body))
	}
	unknown := "conformance-unknown-" + randHex(4)
	want("an unknown event is not an error (200 unknown_event)", r.rcptTok(rcptBody(unknown, user), nil), 200, "unknown_event")
	r.expectStatus("a receipt signed with the wrong secret is refused", r.rcptTok(rcptBody(unknown, user), func(o *tokOpts) { o.secret = []byte("not-the-shared-secret") }), 401)
	r.expectStatus("a notify token cannot be used as a receipt (typ)", r.rcptTok(rcptBody(unknown, user), func(o *tokOpts) { o.typ = "notify" }), 401)
	r.expectStatus("a receipt for another app is refused (aud)", r.rcptTok(rcptBody(unknown, user), func(o *tokOpts) { o.aud = "some-other-app" }), 401)
	r.expectStatus("a receipt not from captainstools is refused (iss)", r.rcptTok(rcptBody(unknown, user), func(o *tokOpts) { o.iss = "some-other-app" }), 401)
	r.expectStatus("an expired receipt is refused", r.rcptTok(rcptBody(unknown, user), func(o *tokOpts) { o.iat = time.Now().Unix() - 200; o.exp = time.Now().Unix() - 120 }), 401)
	r.expectStatus("a receipt that lives too long is refused (exp > now + 600)", r.rcptTok(rcptBody(unknown, user), func(o *tokOpts) { o.exp = time.Now().Unix() + 3600 }), 401)
	t := r.rcptTok(rcptBody(unknown, user), nil)
	st1, _ := r.send(t)
	st2, _ := r.send(t)
	r.report("a replayed receipt token is refused", st1 == 200 && st2 == 401, fmt.Sprintf("first HTTP %d, second HTTP %d", st1, st2))
	r.expectStatus("a receipt with no event_id is refused (400)", r.rcptTok(map[string]any{"state": "read", "by": map[string]any{"id": user}, "at": time.Now().UTC().Format(time.RFC3339)}, nil), 400)
	b := rcptBody(unknown, user)
	b["state"] = "archived"
	r.expectStatus("an unknown state is ignored, not rejected (200)", r.rcptTok(b, nil), 200)
	if knownEvent == "" {
		fmt.Println("SKIP  checks that need an event the app has sent (pass -receipt-event <event id>)")
		return
	}
	k := "conformance-reader-" + randHex(3)
	want("a receipt for a known event is recorded", r.rcptTok(rcptBody(knownEvent, k), nil), 200, "recorded")
	want("the same receipt again (new token) is a duplicate", r.rcptTok(rcptBody(knownEvent, k), nil), 200, "duplicate")
}

func main() {
	offline := flag.Bool("offline", false, "run only the signing self-test (no network)")
	endpoint := flag.String("url", "", "full notify endpoint, e.g. http://localhost:3000/api/v1/notify")
	app := flag.String("app", os.Getenv("SSO_AUDIENCE"), "this app's id (the iss value; same as its SSO_AUDIENCE)")
	capLevel := flag.String("cap", "low", "the highest level Captain's Tools allows this app to send: low, medium or high")
	ackUser := flag.String("ack-user", "", "a Captain's Tools user id of a TEST account, to check that an ack really marks a notification read (needs -cap medium or high)")
	receiptURL := flag.String("receipt-url", "", "an app's receipt endpoint, e.g. http://localhost:3001/ct/receipt: checks the app's side of read status sync")
	receiptEvent := flag.String("receipt-event", "", "an event id the app has sent, for the receipt checks that need a known event")
	flag.Parse()

	fmt.Println("== Signing self-test ==")
	if !selfTest() {
		fmt.Println("\nSigning is wrong. Fix this before anything else.")
		os.Exit(1)
	}
	if *offline {
		fmt.Println("\nOK: signing matches the test vectors.")
		return
	}

	secret := os.Getenv("SSO_SECRET")
	if *receiptURL != "" {
		if *app == "" || secret == "" {
			fmt.Println("\nFor receipt checks set SSO_SECRET (environment), and pass -receipt-url and -app. See README.md.")
			os.Exit(2)
		}
		fmt.Printf("\n== Receipt checks against %s as app %q (we act as Captain's Tools) ==\n", *receiptURL, *app)
		rr := &runner{endpoint: *receiptURL, secret: []byte(secret), app: *app}
		rr.receipt(*receiptEvent)
		fmt.Printf("\n%d passed, %d failed\n", rr.pass, rr.fail)
		if rr.fail > 0 {
			os.Exit(1)
		}
		return
	}
	if *endpoint == "" || *app == "" || secret == "" {
		fmt.Println("\nFor live checks set SSO_SECRET (environment), and pass -url and -app. See README.md.")
		os.Exit(2)
	}
	valid := false
	for _, l := range levels {
		valid = valid || l == *capLevel
	}
	if !valid {
		fmt.Println("-cap must be low, medium or high")
		os.Exit(2)
	}

	fmt.Printf("\n== Live checks against %s as app %q ==\n", *endpoint, *app)
	r := &runner{endpoint: *endpoint, secret: []byte(secret), app: *app}
	r.live(*capLevel)
	fmt.Println("\n-- Read status sync: ack and status --")
	r.liveAck(*capLevel, *ackUser)
	fmt.Printf("\n%d passed, %d failed\n", r.pass, r.fail)
	if r.fail > 0 {
		os.Exit(1)
	}
}
