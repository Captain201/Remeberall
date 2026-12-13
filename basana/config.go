package main

import (
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config comes entirely from environment variables (docs/14-operations.md section 1).
// A bad or missing required value stops start-up with a clear message.
type Config struct {
	Port        string
	ListenAddr  string // LISTEN_ADDR / -listen, default ":"+PORT
	DataDir     string
	DBPath      string // DB_PATH / -db, default DATA_DIR/basana.db
	TLSCert     string // TLS_CERT / -tls-cert: with TLS_KEY, serve HTTPS natively
	TLSKey      string // TLS_KEY / -tls-key
	TZ          string
	Loc         *time.Location
	AppURL      string
	SSOSecret   string // empty = SSO off, open mode
	SSOAudience string
	SSOLoginURL string
	Password    string // BASANA_PASSWORD: shared sign-in password for standalone (open) mode; empty = no sign-in
	AuthMode    string // AUTH_MODE: "" (auto) or "accounts" (require per-user sign-in even before any account exists)
	TrustProxy  bool   // TRUST_PROXY: take the client address and scheme from X-Forwarded-For / X-Forwarded-Proto
	SessionTTL  time.Duration
	NotifyURL   string
	BackupKeep  int
	MaxUploadMB int64
	TrashDays   int
	LogLevel    string

	AdminIDs     map[string]bool
	DevUser      *DevUser
	EditorRoles  []string
	ViewerRoles  []string
	DefaultRole  string
	CTURL        string
	CTToken      string
	BackupTime   string
	DueCheckTime string
	MaxDepth     int
	RatePerMin   int

	SecretKey      string // BASANA_SECRET_KEY, base64 of 32 bytes (Google token encryption)
	GoogleID       string
	GoogleSecret   string
	GoogleAPIKey   string
	GoogleProject  string
	GoogleDomain   string
	GooglePollSecs int
	GoogleAPIBase  string // overridable so tests can point at a fake Google
	GoogleAuthBase string
	GoogleTokenURL string
}

// DevUser is BASANA_DEV_USER=id:name:editor|viewer (open mode role testing).
type DevUser struct{ ID, Name, Access string }

func (c Config) GoogleEnabled() bool {
	return c.GoogleID != "" && c.GoogleSecret != "" && c.SecretKey != "" && c.SSOSecret != ""
}

// roleAccess is the fallback when a login token has no `access` claim.
func (c Config) roleAccess(role string) string {
	if inStrs(c.EditorRoles, role) {
		return "editor"
	}
	if inStrs(c.ViewerRoles, role) {
		return "viewer"
	}
	return c.DefaultRole
}

// HTTPS: people reach BAsana over https, either served natively (TLS_CERT) or through a TLS proxy (APP_URL https).
func (c Config) HTTPS() bool {
	return c.TLSEnabled() || strings.HasPrefix(strings.ToLower(c.AppURL), "https://")
}

// TLSEnabled: this process terminates TLS itself.
func (c Config) TLSEnabled() bool { return c.TLSCert != "" && c.TLSKey != "" }

func loadConfig() (Config, error) {
	env := func(k, d string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return d
	}
	num := func(k string, d int64) (int64, error) {
		v := strings.TrimSpace(os.Getenv(k))
		if v == "" {
			return d, nil
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%s must be a positive whole number (got %q)", k, v)
		}
		return n, nil
	}
	c := Config{
		Port:        env("PORT", "8880"),
		DataDir:     env("DATA_DIR", "./data"),
		TZ:          env("TZ", "Australia/Brisbane"),
		AppURL:      strings.TrimRight(env("APP_URL", ""), "/"),
		SSOSecret:   os.Getenv("SSO_SECRET"),
		SSOAudience: env("SSO_AUDIENCE", "basana"),
		SSOLoginURL: env("SSO_LOGIN_URL", ""),
		NotifyURL:   env("CT_NOTIFY_URL", ""),
		LogLevel:    env("LOG_LEVEL", "info"),
	}
	var err error
	var n int64
	if n, err = num("SSO_SESSION_HOURS", 12); err != nil {
		return c, err
	}
	c.SessionTTL = time.Duration(n) * time.Hour
	if os.Getenv("SESSION_HOURS") != "" { // the general name; SSO_SESSION_HOURS is kept for existing setups
		if n, err = num("SESSION_HOURS", 12); err != nil {
			return c, err
		}
		c.SessionTTL = time.Duration(n) * time.Hour
	}
	switch m := strings.ToLower(env("AUTH_MODE", "auto")); m {
	case "auto":
	case "accounts":
		c.AuthMode = m
	default:
		return c, fmt.Errorf("AUTH_MODE must be auto or accounts (got %q)", m)
	}
	switch strings.ToLower(env("TRUST_PROXY", "")) {
	case "", "0", "false", "no":
	case "1", "true", "yes":
		c.TrustProxy = true
	default:
		return c, fmt.Errorf("TRUST_PROXY must be true or false (got %q)", os.Getenv("TRUST_PROXY"))
	}
	if n, err = num("BACKUP_KEEP", 14); err != nil {
		return c, err
	}
	c.BackupKeep = int(n)
	if c.MaxUploadMB, err = num("MAX_UPLOAD_MB", 25); err != nil {
		return c, err
	}
	if n, err = num("TRASH_DAYS", 30); err != nil {
		return c, err
	}
	c.TrashDays = int(n)
	c.CTURL = strings.TrimRight(env("CT_URL", ""), "/")
	c.CTToken = os.Getenv("CT_API_TOKEN")
	c.BackupTime = env("BACKUP_TIME", "02:00")
	c.DueCheckTime = env("DUE_CHECK_TIME", "06:00")
	for _, k := range []*string{&c.BackupTime, &c.DueCheckTime} {
		if _, e := time.Parse("15:04", *k); e != nil {
			return c, fmt.Errorf("BACKUP_TIME and DUE_CHECK_TIME must look like 06:00 (got %q)", *k)
		}
	}
	if n, err = num("AUTOMATION_MAX_DEPTH", 5); err != nil {
		return c, err
	}
	c.MaxDepth = int(n)
	if n, err = num("AUTOMATION_RATE_PER_MIN", 30); err != nil {
		return c, err
	}
	c.RatePerMin = int(n)
	if n, err = num("GOOGLE_POLL_SECONDS", 90); err != nil {
		return c, err
	}
	c.GooglePollSecs = int(n)
	c.AdminIDs = map[string]bool{}
	for _, id := range strings.Split(os.Getenv("BASANA_ADMINS"), ",") {
		if id = strings.Trim(strings.TrimSpace(id), "\"' \t"); id != "" {
			c.AdminIDs[id] = true
		}
	}
	list := func(k, d string) []string {
		var out []string
		for _, x := range strings.Split(env(k, d), ",") {
			if x = strings.ToLower(strings.TrimSpace(x)); x != "" {
				out = append(out, x)
			}
		}
		return out
	}
	c.EditorRoles = list("SSO_EDITOR_ROLES", "editor,project manager,admin,director")
	c.ViewerRoles = list("SSO_VIEWER_ROLES", "viewer")
	c.DefaultRole = env("SSO_DEFAULT_ROLE", "viewer")
	if c.DefaultRole != "editor" {
		c.DefaultRole = "viewer"
	}
	if d := os.Getenv("BASANA_DEV_USER"); d != "" {
		parts := strings.SplitN(d, ":", 3)
		if len(parts) != 3 || (parts[2] != "editor" && parts[2] != "viewer") {
			return c, fmt.Errorf("BASANA_DEV_USER must look like id:name:editor or id:name:viewer")
		}
		c.DevUser = &DevUser{parts[0], parts[1], parts[2]}
	}
	c.SecretKey = os.Getenv("BASANA_SECRET_KEY")
	if c.SecretKey != "" {
		if k, e := base64.StdEncoding.DecodeString(c.SecretKey); e != nil || len(k) != 32 {
			return c, fmt.Errorf("BASANA_SECRET_KEY must be 32 random bytes, base64 encoded")
		}
	}
	c.GoogleID = os.Getenv("GOOGLE_CLIENT_ID")
	c.GoogleSecret = os.Getenv("GOOGLE_CLIENT_SECRET")
	c.GoogleAPIKey = os.Getenv("GOOGLE_API_KEY")
	c.GoogleProject = os.Getenv("GOOGLE_PROJECT_NUMBER")
	c.GoogleDomain = os.Getenv("GOOGLE_ALLOWED_DOMAIN")
	c.GoogleAPIBase = env("GOOGLE_API_BASE", "https://www.googleapis.com")
	c.GoogleAuthBase = env("GOOGLE_AUTH_BASE", "https://accounts.google.com/o/oauth2/v2/auth")
	c.GoogleTokenURL = env("GOOGLE_TOKEN_URL", "https://oauth2.googleapis.com/token")
	if c.GoogleID != "" && (c.SecretKey == "" || c.SSOSecret == "") {
		log.Printf("[boot] Google is configured but BASANA_SECRET_KEY or SSO_SECRET is missing: Google features stay off")
	}
	if _, err = strconv.Atoi(c.Port); err != nil {
		return c, fmt.Errorf("PORT must be a number (got %q)", c.Port)
	}
	c.ListenAddr = env("LISTEN_ADDR", ":"+c.Port)
	if _, _, e := net.SplitHostPort(c.ListenAddr); e != nil {
		return c, fmt.Errorf("LISTEN_ADDR must look like :8880 or 192.168.1.10:8880 (got %q)", c.ListenAddr)
	}
	c.DBPath = env("DB_PATH", filepath.Join(c.DataDir, "basana.db"))
	c.TLSCert, c.TLSKey = env("TLS_CERT", ""), env("TLS_KEY", "")
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return c, fmt.Errorf("set both TLS_CERT and TLS_KEY to serve HTTPS, or neither to serve HTTP")
	}
	if c.DevUser != nil && c.HTTPS() {
		return c, fmt.Errorf("BASANA_DEV_USER is refused when serving https (APP_URL https or TLS_CERT set)")
	}
	if c.Loc, err = time.LoadLocation(c.TZ); err != nil {
		return c, fmt.Errorf("TZ %q is not a known time zone", c.TZ)
	}
	if c.SSOSecret != "" && len(c.SSOSecret) < 32 {
		return c, fmt.Errorf("SSO_SECRET is set but shorter than 32 characters; use 64 random hex characters")
	}
	if c.SSOAudience != strings.ToLower(c.SSOAudience) || strings.ContainsAny(c.SSOAudience, " _") {
		return c, fmt.Errorf("SSO_AUDIENCE must be lowercase letters, digits and hyphens (got %q)", c.SSOAudience)
	}
	c.Password = os.Getenv("BASANA_PASSWORD")
	if c.Password != "" && len(c.Password) < 8 {
		return c, fmt.Errorf("BASANA_PASSWORD must be at least 8 characters")
	}
	if c.Password != "" && c.SSOSecret != "" {
		log.Printf("[boot] BASANA_PASSWORD is ignored because SSO_SECRET is set (Captain's Tools sign-in is used)")
	}
	if c.SSOSecret == "" && c.Password == "" && c.AuthMode != "accounts" && c.HTTPS() {
		return c, fmt.Errorf("serving https with no sign-in: set AUTH_MODE=accounts (and create a user with `basana user add`), BASANA_PASSWORD or SSO_SECRET (open mode is only allowed over plain http on a private network)")
	}
	return c, nil
}
