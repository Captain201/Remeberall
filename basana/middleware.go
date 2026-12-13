package main

import "net/http"

// securityHeaders sets the header set from docs/13 section 6 on every response.
// WP1 extends the CSP when Google is enabled.
func securityHeaders(next http.Handler) http.Handler { return securityHeadersFor(false, next) }

func securityHeadersFor(google bool, next http.Handler) http.Handler {
	csp := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
		"font-src 'self'; connect-src 'self'; frame-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'"
	if google {
		csp = "default-src 'self'; script-src 'self' https://apis.google.com; style-src 'self' 'unsafe-inline'; " +
			"img-src 'self' data: blob: https://*.googleusercontent.com https://drive.google.com https://*.gstatic.com; font-src 'self'; " +
			"connect-src 'self' https://www.googleapis.com https://content.googleapis.com; " +
			"frame-src 'self' https://docs.google.com https://drive.google.com https://content.googleapis.com https://accounts.google.com; " +
			"frame-ancestors 'none'; base-uri 'none'; object-src 'none'"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin") // Google checks the site (origin) against the API key's website restriction; only the origin is ever sent off-site, never a task URL
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		next.ServeHTTP(w, r)
	})
}
