// BAsana: Captain's in-house replacement for Asana.
//
// One Go binary, one SQLite file under DATA_DIR, no third-party Go modules.
// Read CONTEXT.md for the vocabulary and docs/ for the specification.
package main

import (
	"context"
	"crypto/tls"
	"embed"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // timezones work on the scratch image
)

//go:embed web
var assets embed.FS

// runUID is the unprivileged user the process becomes after preparing /data.
const runUID = 10001

func main() {
	setupLogging()
	code, serveArgs := runCLI(os.Args[1:])
	if code >= 0 {
		os.Exit(code)
	}
	if err := parseFlags(flag.NewFlagSet("basana", flag.ExitOnError), serveArgs); err != nil {
		log.Fatalf("[boot] %v", err)
	}
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("[boot] configuration problem: %v", err)
	}
	time.Local = cfg.Loc

	// While still root (if started as root): prepare the data folder, open the socket (so ports below 1024
	// work) and read the TLS key (so a root-only key file works). Then give up root before anything else.
	if err := prepareDataDir(cfg.DataDir); err != nil {
		log.Fatalf("[boot] data folder %s: %v", cfg.DataDir, err)
	}
	ln, err := listen(cfg)
	if err != nil {
		log.Fatalf("[boot] cannot listen on %s: %v", cfg.ListenAddr, err)
	}
	var certs *certReloader
	if cfg.TLSEnabled() {
		if certs, err = newCertReloader(cfg.TLSCert, cfg.TLSKey); err != nil {
			log.Fatalf("[boot] TLS certificate: %v", err)
		}
	}
	if err := dropPrivileges(); err != nil {
		log.Fatalf("[boot] could not drop privileges: %v", err)
	}
	if err := ensureDataSubdirs(cfg.DataDir); err != nil {
		log.Fatalf("[boot] data folder %s: %v (the folder must be owned by UID %d: sudo chown -R %d:%d data)", cfg.DataDir, err, runUID, runUID, runUID)
	}
	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o750); err != nil {
		log.Fatalf("[db] database folder: %v", err)
	}

	db, err := OpenDB(cfg.DBPath)
	if err != nil {
		log.Fatalf("[db] cannot open database %s: %v", cfg.DBPath, err)
	}
	defer db.Close()

	if err := migrate(db); err != nil {
		log.Fatalf("[db] migration failed: %v", err)
	}
	app := newApp(cfg, db)
	app.pruneAllFollowers()
	app.pruneAudit()
	web, err := fs.Sub(assets, "web")
	if err != nil {
		log.Fatalf("[boot] %v", err)
	}
	app.static = newStatic(web)

	srv := newServer(cfg, app.routes())
	scheme := "http"
	if certs != nil {
		srv.TLSConfig = tlsConfig(certs)
		scheme = "https"
	}
	log.Printf("[boot] BAsana %s (%s) built %s, listening %s://%s, data %s, db %s, sso=%v, tz=%s",
		Version, commit, built, scheme, cfg.ListenAddr, cfg.DataDir, cfg.DBPath, cfg.SSOSecret != "", cfg.TZ)
	log.Printf("[boot] admins from BASANA_ADMINS: %d", len(cfg.AdminIDs))
	app.startBackground()

	go func() {
		var err error
		if certs != nil {
			err = srv.ServeTLS(ln, "", "") // certificates come from TLSConfig.GetCertificate
		} else {
			err = srv.Serve(ln)
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("[boot] server: %v", err)
		}
	}()

	// Graceful shutdown on SIGTERM (systemd, OpenRC, docker stop) or SIGINT (Ctrl+C): stop accepting requests,
	// let running ones finish (10 s), stop background work, then the deferred db.Close() checkpoints and closes.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	sig := <-stop
	log.Printf("[boot] shutting down (%v)", sig)
	app.hub.closeAll() // live streams never go idle on their own
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	close(app.stop)
	log.Printf("[boot] stopped")
}

// App holds what every handler needs.
type App struct {
	cfg        Config
	db         *DB
	static     *staticFiles
	started    time.Time
	hub        *Hub
	jti        *jtiSet
	lim        *limiter
	engine     *Engine
	openOnce   sync.Once
	loginLim   *loginLimiter
	// haveAccounts / accountsChecked: see accountsExist (accounts.go)
	haveAccounts    atomic.Bool
	accountsChecked atomic.Int64
	outboxKick chan struct{}
	stop       chan struct{}
}

func newApp(cfg Config, db *DB) *App {
	a := &App{cfg: cfg, db: db, started: time.Now(), hub: newHub(), jti: newJTISet(), lim: &limiter{m: map[string]*bucket{}},
		outboxKick: make(chan struct{}, 1), stop: make(chan struct{}), loginLim: newLoginLimiter()}
	a.engine = newEngine(a)
	return a
}

// startBackground launches the Automation worker, the notification sender and the scheduler.
func (a *App) startBackground() {
	go a.engine.loop(a.stop)
	go a.outboxLoop(a.stop)
	go a.schedulerLoop(a.stop)
	go a.googleLoop(a.stop)
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		// Public and minimal on purpose (baseline section 8): nothing but ok.
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	})
	mux.HandleFunc("POST /sso", a.handleSSO)
	mux.HandleFunc("POST /sso/logout", a.handleSSOLogout)
	mux.HandleFunc("POST /ct/receipt", a.handleReceipt)
	mux.HandleFunc("/ct/status", a.handleCTStatus)
	mux.HandleFunc("POST /login", a.handleLogin)
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusSeeOther) })
	mux.HandleFunc("POST /logout", a.handleLogout)

	mux.HandleFunc("GET /api/me", a.withUser(a.handleMe))
	mux.HandleFunc("GET /api/version", a.withUser(a.handleVersion))
	mux.HandleFunc("GET /api/changelog", a.withUser(a.handleChangelog))
	mux.HandleFunc("GET /api/ping", a.handlePing)
	mux.HandleFunc("GET /api/bootstrap", a.withUser(a.handleBootstrap))
	mux.HandleFunc("GET /api/stream", a.withUser(a.handleStream))
	mux.HandleFunc("GET /api/delta", a.withUser(a.handleDelta))
	mux.HandleFunc("POST /api/cmd", a.withUser(a.handleCmd))
	mux.HandleFunc("POST /api/cmds", a.withUser(a.handleCmd))
	mux.HandleFunc("GET /api/activity", a.withUser(a.handleActivity))
	mux.HandleFunc("GET /api/audit", a.withUser(a.handleAuditLog))
	mux.HandleFunc("GET /api/runs", a.withUser(a.handleRuns))
	mux.HandleFunc("GET /api/trash", a.withUser(a.handleTrash))
	mux.HandleFunc("GET /api/export", a.withUser(a.handleExport))
	mux.HandleFunc("POST /api/upload", a.withUser(a.handleUpload))
	mux.HandleFunc("GET /files/{id}/{filename}", a.withUser(a.handleDownload))

	mux.HandleFunc("GET /api/admin/about", a.adminOnly(a.handleAbout))
	mux.HandleFunc("GET /api/admin/storage", a.adminOnly(a.handleStorage))
	mux.HandleFunc("POST /api/admin/backup", a.adminOnly(a.handleBackupNow))
	mux.HandleFunc("POST /api/admin/restore", a.adminOnly(a.handleRestore))
	mux.HandleFunc("GET /api/admin/backups", a.adminOnly(a.handleBackups))
	mux.HandleFunc("GET /api/admin/backups/{name}", a.adminOnly(a.handleBackups))
	mux.HandleFunc("POST /api/admin/test-notify", a.adminOnly(a.handleTestNotify))

	a.googleRoutes(mux)
	mux.Handle("/", a.static)
	return securityHeadersFor(a.cfg.GoogleEnabled(), a.secureRequest, a.gate(mux))
}

// healthcheck asks the local server for /healthz (so it also checks the database). Exit 0 = healthy. It reads the same settings as the server,
// so it follows LISTEN_ADDR and TLS (the certificate is not checked: this only ever talks to itself).
func healthcheck() int {
	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	host, port, _ := net.SplitHostPort(cfg.ListenAddr)
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	scheme := "http"
	tr := &http.Transport{}
	if cfg.TLSEnabled() {
		scheme = "https"
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // talking to ourselves; see above
	}
	c := http.Client{Timeout: 3 * time.Second, Transport: tr}
	resp, err := c.Get(scheme + "://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 1
	}
	return 0
}
