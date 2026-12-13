// Package notify sends notifications to Captain's Tools.
// Contract: INTER-APP-NOTIFICATIONS.md (v1). Standard library only. Copy this file into your app.
//
//	c := &notify.Client{URL: os.Getenv("CT_NOTIFY_URL"), Secret: os.Getenv("SSO_SECRET"), App: os.Getenv("SSO_AUDIENCE")}
//	outcome, status, err := c.Send(ctx, notify.Event{ID: eventID, Type: "quote.sent", Level: "high", Title: "Quote sent: Smith Street"})
//
// Send makes ONE attempt. Keep events in a persistent queue (a table or a file, not memory)
// and call Send again, using Backoff, until the outcome is Delivered or Drop. Keep the same
// Event.ID on every retry. A fresh token is made for each attempt.
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Recipients struct {
	Roles []string `json:"roles,omitempty"` // role keys, e.g. "project-manager"
	Users []string `json:"users,omitempty"` // Captain's Tools user ids (the "sub" from SSO)
}
type Actor struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}
type Ref struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

// Event is the notification itself. Only ID, Type, Level and Title are required.
type Event struct {
	ID      string         `json:"id"`                // unique per business event, stable across retries (a UUID is ideal)
	Type    string         `json:"type"`              // lowercase dotted name, e.g. "quote.sent"
	Level   string         `json:"level"`             // "low", "medium" or "high"
	Title   string         `json:"title"`             // 1-100 characters, plain text
	Message string         `json:"message,omitempty"` // up to 500 characters, plain text
	To      *Recipients    `json:"to,omitempty"`
	Link    string         `json:"link,omitempty"` // a path inside YOUR app, starting with a single "/"
	At      string         `json:"at,omitempty"`   // RFC 3339 time it happened
	Actor   *Actor         `json:"actor,omitempty"`
	Ref     *Ref           `json:"ref,omitempty"`
	Meta    map[string]any `json:"meta,omitempty"` // up to 10 small values; never secrets or personal data
}

type Client struct {
	URL    string       // e.g. http://captains-tools:3000/api/v1/notify
	Secret string       // SSO_SECRET, used as literal text (never decoded)
	App    string       // SSO_AUDIENCE: this app's id, sent as "iss"
	HTTP   *http.Client // optional; defaults to a 5 second timeout
}

type Outcome int

const (
	// Delivered: Captain's Tools accepted it (or already had it). Remove it from your queue.
	Delivered Outcome = iota
	// Retry: network error, 5xx, 429, 401 or 403. Try again later. 401 and 403 are usually a
	// configuration problem (secret, app id, app not enabled) that someone will fix.
	Retry
	// Drop: 400 or 413. The event itself is invalid, so retrying cannot help. Log it loudly.
	Drop
)

type envelope struct {
	V     int    `json:"v"`
	Typ   string `json:"typ"`
	Aud   string `json:"aud"`
	Iss   string `json:"iss"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
	Jti   string `json:"jti"`
	Event Event  `json:"event"`
}

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// sign returns base64url(payload) + "." + base64url(HMAC-SHA256(secret, base64url(payload))).
func sign(secret []byte, payload string) string {
	p := b64u([]byte(payload))
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	return p + "." + b64u(m.Sum(nil))
}

func (c *Client) token(ev Event, now time.Time) (string, error) {
	j := make([]byte, 8)
	if _, err := rand.Read(j); err != nil {
		return "", err
	}
	raw, err := json.Marshal(envelope{V: 1, Typ: "notify", Aud: "captainstools", Iss: c.App,
		Iat: now.Unix(), Exp: now.Unix() + 60, Jti: hex.EncodeToString(j), Event: ev})
	if err != nil {
		return "", err
	}
	return sign([]byte(c.Secret), string(raw)), nil
}

// Send makes one attempt. The returned int is the HTTP status (0 if the request never completed).
func (c *Client) Send(ctx context.Context, ev Event) (Outcome, int, error) {
	t, err := c.token(ev, time.Now())
	if err != nil {
		return Drop, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL, strings.NewReader(url.Values{"t": {t}}.Encode()))
	if err != nil {
		return Drop, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h := c.HTTP
	if h == nil {
		h = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := h.Do(req)
	if err != nil {
		return Retry, 0, err // Captain's Tools is down or unreachable
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return Delivered, resp.StatusCode, nil
	case resp.StatusCode == 400 || resp.StatusCode == 413:
		return Drop, resp.StatusCode, nil
	default:
		return Retry, resp.StatusCode, nil
	}
}

var schedule = []time.Duration{5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour}

// Backoff returns how long to wait before the next attempt (attempt counts from 1 for the
// first retry), and false once the event is more than 24 hours old and should be given up.
func Backoff(attempt int, age time.Duration) (time.Duration, bool) {
	if age > 24*time.Hour {
		return 0, false
	}
	if attempt < 1 {
		attempt = 1
	}
	if attempt > len(schedule) {
		attempt = len(schedule)
	}
	return schedule[attempt-1], true
}
