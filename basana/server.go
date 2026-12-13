package main

import (
	"crypto/tls"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

// Server timeouts. Long transfers (the live stream, uploads, downloads, exports, restores) extend their own
// deadlines with http.ResponseController (see extendDeadlines), so these can stay short for everything else.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 60 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
	longTransfer      = 15 * time.Minute
)

func newServer(cfg Config, h http.Handler) *http.Server {
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          log.New(log.Writer(), "[http] ", 0), // through the structured writer (logging.go)
	}
	return srv
}

// listen opens the socket. It is called while still root (when started as root), so ports below 1024 work
// before privileges are dropped.
func listen(cfg Config) (net.Listener, error) { return net.Listen("tcp", cfg.ListenAddr) }

// certReloader loads the certificate while still root (so a root-only key works) and then re-reads the files
// when they change, so a renewed certificate is picked up without a restart. If a re-read fails (for example
// the files are not readable after dropping privileges), the certificate already loaded keeps being used.
type certReloader struct {
	certFile, keyFile string
	mu                sync.Mutex
	cert              *tls.Certificate
	mod               time.Time
	checked           time.Time
}

func newCertReloader(certFile, keyFile string) (*certReloader, error) {
	r := &certReloader{certFile: certFile, keyFile: keyFile}
	if err := r.load(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *certReloader) load() error {
	c, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		return err
	}
	r.cert = &c
	if st, err := os.Stat(r.certFile); err == nil {
		r.mod = st.ModTime()
	}
	return nil
}

func (r *certReloader) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.checked) > time.Minute {
		r.checked = time.Now()
		if st, err := os.Stat(r.certFile); err == nil && st.ModTime().After(r.mod) {
			if err := r.load(); err != nil {
				log.Printf("[tls] could not reload the certificate, keeping the old one: %v", err)
			} else {
				log.Printf("[tls] reloaded the certificate")
			}
		}
	}
	return r.cert, nil
}

func tlsConfig(r *certReloader) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: r.get}
}

// extendDeadlines gives one long request (stream, upload, download, export, restore) more time than the
// server-wide timeouts. A zero duration removes the deadline (the live stream stays open indefinitely).
// Errors are ignored: test recorders and some wrappers do not support deadlines.
func extendDeadlines(w http.ResponseWriter, d time.Duration) {
	rc := http.NewResponseController(w)
	var t time.Time
	if d > 0 {
		t = time.Now().Add(d)
	}
	_ = rc.SetReadDeadline(t)
	_ = rc.SetWriteDeadline(t)
}
