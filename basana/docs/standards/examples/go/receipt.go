package notify

// Read status sync: INTER-APP-NOTIFICATIONS.md section 14. Standard library only. Copy this file
// next to notify.go.
//
//	Receiving receipts (your app's POST /ct/receipt handler):
//	    store := notify.NewJTIStore()
//	    r, err := notify.VerifyReceipt([]byte(secret), "quoteregister", token, time.Now(), store)
//	    // err != nil: reply 401 with no detail. Otherwise record (r.EventID, r.By.ID, r.At)
//	    // idempotently and reply 200 {"ok":true,"status":"recorded"|"duplicate"|"unknown_event"}.
//
//	Sending an ack (when a signed-in person opens an item you sent a notification about):
//	    guard := notify.NewAckGuard(time.Hour)
//	    if guard.Allow(userID, "quote", "Q-1042", time.Now()) {
//	        // put it in your persistent queue, then in the background:
//	        outcome, res, status, err := c.Ack(ctx, notify.AckRequest{Ref: &notify.Ref{Kind: "quote", ID: "Q-1042"}, ByID: userID})
//	    }
//
//	An app with its own bell acks by event id when someone reads a bell entry (section 14.10):
//	    c.Ack(ctx, notify.AckRequest{EventID: bellEntry.EventID, ByID: userID})
//	Send it once per person per event: keep your own record of which acks were answered.
//
// Ack and Status make ONE attempt each. Use the same outcome rules and Backoff as Send.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ---- Receiving receipts ----------------------------------------------------

type ReceiptBy struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Receipt is the receipt object of a verified token (section 14.3).
type Receipt struct {
	EventID    string    `json:"event_id"`
	State      string    `json:"state"` // "read". Ignore states you do not know.
	By         ReceiptBy `json:"by"`
	At         string    `json:"at"`
	Via        string    `json:"via"`
	Recipients int       `json:"recipients"`
	Read       int       `json:"read"`
}

type receiptEnvelope struct {
	V       int      `json:"v"`
	Typ     string   `json:"typ"`
	Aud     string   `json:"aud"`
	Iss     string   `json:"iss"`
	Exp     int64    `json:"exp"`
	Jti     string   `json:"jti"`
	Receipt *Receipt `json:"receipt"`
}

// JTIStore remembers token ids until they expire, so a token can be used once. In memory is fine for a
// token that lives 60 seconds; use a shared store if you run more than one copy of your app.
type JTIStore struct {
	mu   sync.Mutex
	seen map[string]int64
}

func NewJTIStore() *JTIStore { return &JTIStore{seen: map[string]int64{}} }

// Use records jti and reports false if it was already used.
func (s *JTIStore) Use(jti string, exp int64, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.seen {
		if e+5 < now.Unix() {
			delete(s.seen, k)
		}
	}
	if _, dup := s.seen[jti]; dup {
		return false
	}
	s.seen[jti] = exp
	return true
}

var ErrReceiptRefused = errors.New("receipt refused")

// VerifyReceipt checks a receipt token exactly as the sign-in tokens are checked: signature first
// (constant time), then typ, aud (this app), iss (captainstools), exp (5 second skew, at most 600
// seconds ahead) and single use. Any failure returns ErrReceiptRefused: reply 401 and give no detail.
func VerifyReceipt(secret []byte, app, token string, now time.Time, jti *JTIStore) (*Receipt, error) {
	i := strings.LastIndex(token, ".")
	if i < 1 {
		return nil, ErrReceiptRefused
	}
	p, sig := token[:i], token[i+1:]
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	got, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(sig, "="))
	if err != nil || !hmac.Equal(got, m.Sum(nil)) {
		return nil, ErrReceiptRefused
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p, "="))
	if err != nil {
		return nil, ErrReceiptRefused
	}
	var e receiptEnvelope
	if json.Unmarshal(raw, &e) != nil || e.Typ != "receipt" || e.Aud != app || e.Iss != "captainstools" {
		return nil, ErrReceiptRefused
	}
	if e.Exp+5 < now.Unix() || e.Exp > now.Unix()+600 || e.Jti == "" {
		return nil, ErrReceiptRefused
	}
	if jti != nil && !jti.Use(e.Jti, e.Exp, now) {
		return nil, ErrReceiptRefused
	}
	if e.Receipt == nil || e.Receipt.EventID == "" || e.Receipt.By.ID == "" {
		return nil, errors.New("receipt malformed") // reply 400
	}
	return e.Receipt, nil
}

// ---- Sending acks and status queries -----------------------------------------

// AckRequest says a person opened an item. Give Ref (preferred) or EventID, and the person's
// Captain's Tools user id from the VERIFIED session (the sign-in token's "sub"), never from the browser.
type AckRequest struct {
	Ref     *Ref   // the same kind and id you used when sending
	EventID string // alternatively, one specific event
	ByID    string
	At      string // optional RFC 3339
}

type AckResult struct {
	Status string   `json:"status"` // "marked", "already_read" or "not_found"
	Marked int      `json:"marked"`
	Events []string `json:"events"` // event ids now read: update your own record
}

type StatusEntry struct {
	ID         string `json:"id"`
	State      string `json:"state"` // "read", "unread", "no_inbox" or "unknown"
	Recipients int    `json:"recipients"`
	Read       int    `json:"read"`
	Readers    []struct {
		ID string `json:"id"`
		At string `json:"at"`
	} `json:"readers"`
}

func (c *Client) mintBody(typ, key string, body any, now time.Time) (string, error) {
	j := make([]byte, 8)
	if _, err := rand.Read(j); err != nil {
		return "", err
	}
	raw, err := json.Marshal(map[string]any{"v": 1, "typ": typ, "aud": "captainstools", "iss": c.App,
		"iat": now.Unix(), "exp": now.Unix() + 60, "jti": hex.EncodeToString(j), key: body})
	if err != nil {
		return "", err
	}
	return sign([]byte(c.Secret), string(raw)), nil
}

// post sends one token to endpoint and classifies the answer like Send does.
func (c *Client) post(ctx context.Context, endpoint, token string, out any) (Outcome, int, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(url.Values{"t": {token}}.Encode()))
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
		return Retry, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<18))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		if out != nil {
			_ = json.Unmarshal(b, out)
		}
		return Delivered, resp.StatusCode, nil
	case resp.StatusCode == 400 || resp.StatusCode == 413:
		return Drop, resp.StatusCode, nil
	default:
		return Retry, resp.StatusCode, nil
	}
}

// Ack tells Captain's Tools that a person opened an item (section 14.4). c.URL is the notify
// address; the ack goes to c.URL + "/ack".
func (c *Client) Ack(ctx context.Context, a AckRequest) (Outcome, AckResult, int, error) {
	body := map[string]any{"by": map[string]any{"id": a.ByID}}
	if a.Ref != nil {
		body["ref"] = map[string]any{"kind": a.Ref.Kind, "id": a.Ref.ID}
	}
	if a.EventID != "" {
		body["event_id"] = a.EventID
	}
	if a.At != "" {
		body["at"] = a.At
	}
	t, err := c.mintBody("ack", "ack", body, time.Now())
	if err != nil {
		return Drop, AckResult{}, 0, err
	}
	var res AckResult
	o, st, err := c.post(ctx, strings.TrimRight(c.URL, "/")+"/ack", t, &res)
	return o, res, st, err
}

// Status asks what happened to up to 100 of your events (section 14.5), c.URL + "/status".
func (c *Client) Status(ctx context.Context, ids []string) (Outcome, []StatusEntry, int, error) {
	t, err := c.mintBody("status", "status", map[string]any{"events": ids}, time.Now())
	if err != nil {
		return Drop, nil, 0, err
	}
	var res struct {
		Events []StatusEntry `json:"events"`
	}
	o, st, err := c.post(ctx, strings.TrimRight(c.URL, "/")+"/status", t, &res)
	return o, res.Events, st, err
}

// AckGuard allows at most one ack per person per item per window (the contract asks for one an hour),
// so opening the same page repeatedly does not flood Captain's Tools.
type AckGuard struct {
	mu     sync.Mutex
	window time.Duration
	last   map[string]time.Time
}

func NewAckGuard(window time.Duration) *AckGuard {
	return &AckGuard{window: window, last: map[string]time.Time{}}
}

func (g *AckGuard) Allow(userID, kind, id string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	k := userID + "|" + kind + "|" + id
	if t, ok := g.last[k]; ok && now.Sub(t) < g.window {
		return false
	}
	g.last[k] = now
	return true
}
