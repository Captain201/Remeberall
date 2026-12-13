package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Token format shared by sign-in, logout, notify, receipt, ack and status
// (docs/standards/sso/SSO-CLIENT-SPEC.md section 3):
//   base64url(payload) + "." + base64url(HMAC-SHA256(secret, base64url(payload)))
// base64url has no padding. The signature covers the ENCODED payload string.

var b64 = base64.RawURLEncoding

func makeToken(secret string, payload map[string]any) string {
	pj, _ := json.Marshal(payload)
	enc := b64.EncodeToString(pj)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(enc))
	return enc + "." + b64.EncodeToString(m.Sum(nil))
}

var errToken = errors.New("invalid token")

// verifyToken checks the signature (constant time) BEFORE parsing anything, then decodes the payload.
func verifyToken(secret, tok string) (map[string]any, error) {
	tok = strings.TrimSpace(tok)
	i := strings.LastIndex(tok, ".")
	if i < 0 || secret == "" {
		return nil, errToken
	}
	enc, sig := tok[:i], strings.TrimRight(tok[i+1:], "=")
	want, err := b64.DecodeString(sig)
	if err != nil {
		return nil, errToken
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(enc))
	if !hmac.Equal(m.Sum(nil), want) {
		return nil, errToken
	}
	raw, err := b64.DecodeString(strings.TrimRight(enc, "="))
	if err != nil {
		return nil, errToken
	}
	var p map[string]any
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, errToken
	}
	return p, nil
}

// checkClaims applies the standard checks in order: typ, aud, exp window, sub (for login/logout).
// `now` is injected so tests can use the standards' fixed vectors.
func checkClaims(p map[string]any, typ, aud string, now time.Time, needSub bool) error {
	t, _ := p["typ"].(string)
	if t == "" {
		t = "login"
	}
	if t != typ {
		return errToken
	}
	okAud := false
	switch a := p["aud"].(type) {
	case string:
		okAud = a == aud
	case []any:
		for _, x := range a {
			if s, _ := x.(string); s == aud {
				okAud = true
			}
		}
	}
	if !okAud {
		return errToken
	}
	exp, ok := p["exp"].(float64)
	if !ok || exp != float64(int64(exp)) {
		return errToken
	}
	n := float64(now.Unix())
	if n > exp+5 || exp > n+600 {
		return errToken
	}
	if needSub {
		if sub(p) == "" {
			return errToken
		}
	}
	return nil
}

// sub returns the token's subject as a string (numbers are converted).
func sub(p map[string]any) string {
	switch v := p["sub"].(type) {
	case string:
		return v
	case float64:
		return strings.TrimRight(strings.TrimRight(formatFloat(v), "0"), ".")
	}
	return ""
}

func formatFloat(f float64) string {
	return strings.TrimSpace(strings.Replace(jsonNum(f), "e+", "e", 1))
}
func jsonNum(f float64) string { b, _ := json.Marshal(f); return string(b) }

// jtiSet remembers single-use token ids until they expire.
type jtiSet struct {
	mu sync.Mutex
	m  map[string]int64
}

func newJTISet() *jtiSet { return &jtiSet{m: map[string]int64{}} }

// use returns false if the id was already seen.
func (s *jtiSet) use(id string, exp int64, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.m {
		if e < now.Unix()-10 {
			delete(s.m, k)
		}
	}
	if _, seen := s.m[id]; seen {
		return false
	}
	s.m[id] = exp
	return true
}

// tokenID is the replay key: jti, or the signature when jti is absent.
func tokenID(p map[string]any, tok string) string {
	if j, _ := p["jti"].(string); j != "" {
		return j
	}
	if i := strings.LastIndex(tok, "."); i >= 0 {
		return tok[i+1:]
	}
	return tok
}

// safeNext allows only a path inside the app (standards INTER-APP-SSO section 5).
func safeNext(n string) string {
	if n == "" || len(n) > 500 || n[0] != '/' || strings.HasPrefix(n, "//") || strings.Contains(n, "\\") {
		return "/"
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f {
			return "/"
		}
	}
	if i := strings.Index(n, "://"); i >= 0 && i < strings.Index(n+"?", "?") {
		return "/"
	}
	return n
}
