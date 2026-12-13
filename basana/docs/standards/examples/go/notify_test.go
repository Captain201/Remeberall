package notify

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The published test vector (INTER-APP-NOTIFICATIONS.md section 5).
const (
	vSecret  = "test-secret-0123456789abcdef-test-secret"
	vPayload = `{"v":1,"typ":"notify","aud":"captainstools","iss":"quoteregister","iat":1893455940,"exp":1893456000,"jti":"5d4c3b2a19080716","event":{"id":"3f2b8c1e-6a4d-4b7e-9c10-2d5e7a9b1c33","type":"quote.sent","level":"high","title":"Quote sent: Smith Street fit-out","message":"Quote Q-1042 was marked as sent to the client.","to":{"roles":["project-manager"],"users":["7"]},"link":"/quotes/Q-1042","at":"2029-12-31T23:58:30Z","actor":{"id":"7","name":"Noah"},"ref":{"kind":"quote","id":"Q-1042","label":"Smith Street fit-out"}}}`
	vToken   = `eyJ2IjoxLCJ0eXAiOiJub3RpZnkiLCJhdWQiOiJjYXB0YWluc3Rvb2xzIiwiaXNzIjoicXVvdGVyZWdpc3RlciIsImlhdCI6MTg5MzQ1NTk0MCwiZXhwIjoxODkzNDU2MDAwLCJqdGkiOiI1ZDRjM2IyYTE5MDgwNzE2IiwiZXZlbnQiOnsiaWQiOiIzZjJiOGMxZS02YTRkLTRiN2UtOWMxMC0yZDVlN2E5YjFjMzMiLCJ0eXBlIjoicXVvdGUuc2VudCIsImxldmVsIjoiaGlnaCIsInRpdGxlIjoiUXVvdGUgc2VudDogU21pdGggU3RyZWV0IGZpdC1vdXQiLCJtZXNzYWdlIjoiUXVvdGUgUS0xMDQyIHdhcyBtYXJrZWQgYXMgc2VudCB0byB0aGUgY2xpZW50LiIsInRvIjp7InJvbGVzIjpbInByb2plY3QtbWFuYWdlciJdLCJ1c2VycyI6WyI3Il19LCJsaW5rIjoiL3F1b3Rlcy9RLTEwNDIiLCJhdCI6IjIwMjktMTItMzFUMjM6NTg6MzBaIiwiYWN0b3IiOnsiaWQiOiI3IiwibmFtZSI6Ik5vYWgifSwicmVmIjp7ImtpbmQiOiJxdW90ZSIsImlkIjoiUS0xMDQyIiwibGFiZWwiOiJTbWl0aCBTdHJlZXQgZml0LW91dCJ9fX0._aui3T0PYyz42TaBb5gPQ2OQuGhAKhxvcvqA4js8-kw`
)

func TestSignatureMatchesPublishedVector(t *testing.T) {
	if got := sign([]byte(vSecret), vPayload); got != vToken {
		t.Fatalf("signature mismatch:\n got %s\nwant %s", got, vToken)
	}
}

func TestTokenShape(t *testing.T) {
	c := &Client{Secret: vSecret, App: "quoteregister"}
	tok, err := c.token(Event{ID: "evt-12345678", Type: "quote.sent", Level: "high", Title: "Hi"}, time.Unix(1893455940, 0))
	if err != nil {
		t.Fatal(err)
	}
	i := strings.LastIndex(tok, ".")
	if tok != sign([]byte(vSecret), mustDecode(t, tok[:i])) {
		t.Fatal("token does not verify against its own payload")
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(mustDecode(t, tok[:i])), &p); err != nil {
		t.Fatal(err)
	}
	if p["typ"] != "notify" || p["aud"] != "captainstools" || p["iss"] != "quoteregister" || p["exp"].(float64)-p["iat"].(float64) != 60 {
		t.Fatalf("unexpected envelope: %v", p)
	}
}

func TestBackoff(t *testing.T) {
	if d, ok := Backoff(1, 0); !ok || d != 5*time.Second {
		t.Fatalf("first retry: %v %v", d, ok)
	}
	if d, ok := Backoff(50, time.Hour); !ok || d != 6*time.Hour {
		t.Fatalf("capped retry: %v %v", d, ok)
	}
	if _, ok := Backoff(3, 25*time.Hour); ok {
		t.Fatal("should give up after 24 hours")
	}
}

func mustDecode(t *testing.T, s string) string {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
