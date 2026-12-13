package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// Password hashing for local accounts: PBKDF2-HMAC-SHA256 from the standard library (Go 1.24), a random
// 16-byte salt per password, a 32-byte key, and the iteration count stored with the hash so it can be raised
// later (verifyPassword reports when a stored hash should be upgraded at the next sign-in).
//
// Stored form: pbkdf2-sha256$<iterations>$<salt, base64>$<key, base64>

// pbkdf2Iterations follows OWASP's guidance for PBKDF2-HMAC-SHA256 (600,000). Tests lower it.
var pbkdf2Iterations = 600_000

const (
	pwScheme       = "pbkdf2-sha256"
	pwSaltLen      = 16
	pwKeyLen       = 32
	minPasswordLen = 10
	maxPasswordLen = 1024 // bounds the work one sign-in attempt can cause
)

var pwB64 = base64.RawStdEncoding

func hashPassword(pw string) (string, error) {
	if len(pw) < minPasswordLen {
		return "", fmt.Errorf("the password must be at least %d characters", minPasswordLen)
	}
	if len(pw) > maxPasswordLen {
		return "", fmt.Errorf("the password must be at most %d characters", maxPasswordLen)
	}
	salt := make([]byte, pwSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, pbkdf2Iterations, pwKeyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s", pwScheme, pbkdf2Iterations, pwB64.EncodeToString(salt), pwB64.EncodeToString(key)), nil
}

// verifyPassword checks pw against a stored hash in constant time. rehash is true when the password is right
// but the hash uses fewer iterations than today's setting. A malformed hash never matches.
func verifyPassword(stored, pw string) (ok, rehash bool) {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != pwScheme || len(pw) > maxPasswordLen {
		return false, false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 || iter > 10_000_000 {
		return false, false
	}
	salt, err1 := pwB64.DecodeString(parts[2])
	want, err2 := pwB64.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false, false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	if err != nil {
		return false, false
	}
	ok = subtle.ConstantTimeCompare(got, want) == 1
	return ok, ok && iter < pbkdf2Iterations
}

// dummyHash is checked when a sign-in names an unknown user, so that answer takes as long as a wrong password
// and the response time does not reveal which usernames exist.
var dummyHash = sync.OnceValue(func() string {
	h, _ := hashPassword(randHex(16))
	return h
})
