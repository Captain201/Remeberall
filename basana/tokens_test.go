package main

import (
	"testing"
	"time"
)

const vecSecret = "test-secret-0123456789abcdef-test-secret"
const vecToken = "eyJ2IjoxLCJ0eXAiOiJsb2dpbiIsImF1ZCI6InJhY2tidWlsZGVyIiwic3ViIjoiNyIsIm5hbWUiOiJOb2FoIiwicm9sZSI6Ik1hbmFnZXIiLCJhY2Nlc3MiOiJlZGl0b3IiLCJlbWFpbCI6Im5vYWhAZXhhbXBsZS5jb20iLCJleHAiOjE4OTM0NTYwMDAsImp0aSI6ImYzYTljMWQyZTRiNTA2MTcifQ.LRRXDNt_iEcBXliPY6sjaKPamiNkOPixvm4hRj0VcsA"

func TestSSOStandardsVector(t *testing.T) {
	p, err := verifyToken(vecSecret, vecToken)
	if err != nil {
		t.Fatalf("standards vector must verify: %v", err)
	}
	if p["sub"] != "7" || p["access"] != "editor" {
		t.Fatalf("payload: %v", p)
	}
	now := time.Unix(1893456000-60, 0)
	if err := checkClaims(p, "login", "rackbuilder", now, true); err != nil {
		t.Fatalf("claims: %v", err)
	}
	if err := checkClaims(p, "login", "basana", now, true); err == nil {
		t.Fatal("wrong audience accepted")
	}
	if _, err := verifyToken(vecSecret+"x", vecToken); err == nil {
		t.Fatal("wrong secret accepted")
	}
	if _, err := verifyToken(vecSecret, vecToken[:len(vecToken)-2]+"AA"); err == nil {
		t.Fatal("tampered signature accepted")
	}
}

func TestClaimFailures(t *testing.T) {
	now := time.Now()
	base := func() map[string]any {
		return map[string]any{"typ": "login", "aud": "basana", "sub": "1", "exp": float64(now.Add(time.Minute).Unix())}
	}
	if err := checkClaims(base(), "login", "basana", now, true); err != nil {
		t.Fatalf("good token rejected: %v", err)
	}
	cases := map[string]func(m map[string]any){
		"wrong typ":      func(m map[string]any) { m["typ"] = "logout" },
		"wrong aud":      func(m map[string]any) { m["aud"] = "other" },
		"expired":        func(m map[string]any) { m["exp"] = float64(now.Add(-time.Minute).Unix()) },
		"too far ahead":  func(m map[string]any) { m["exp"] = float64(now.Add(time.Hour).Unix()) },
		"missing sub":    func(m map[string]any) { delete(m, "sub") },
		"fractional exp": func(m map[string]any) { m["exp"] = float64(now.Unix()) + 0.5 },
	}
	for name, mut := range cases {
		m := base()
		mut(m)
		if err := checkClaims(m, "login", "basana", now, true); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestSafeNext(t *testing.T) {
	long := "/" + string(make([]byte, 600))
	for _, bad := range []string{"//evil.example", "https://evil.example", `/\evil`, long, "", "evil"} {
		if got := safeNext(bad); got != "/" {
			t.Errorf("safeNext(%q) = %q", bad, got)
		}
	}
	if got := safeNext("/?task=5"); got != "/?task=5" {
		t.Errorf("valid next mangled: %q", got)
	}
}

func TestJTIReplay(t *testing.T) {
	j := newJTISet()
	now := time.Now()
	exp := now.Add(time.Minute).Unix()
	if !j.use("a", exp, now) {
		t.Fatal("first use refused")
	}
	if j.use("a", exp, now) {
		t.Fatal("replay accepted")
	}
}
