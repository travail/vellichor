// Package httpmw provides HTTP middleware and ogen error handlers for request
// correlation, structured access logging, and unified JSON error responses.
package httpmw

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// RequestIDHeader is the HTTP header carrying the request identifier.
const RequestIDHeader = "X-Request-ID"

type requestIDKey struct{}

type requestMetadataKey struct{}

// MaxUserAgentRunes is the maximum rune length stored for User-Agent metadata.
const MaxUserAgentRunes = 512

// RequestMetadata holds sanitized client IP and User-Agent extracted from an
// HTTP request.
type RequestMetadata struct {
	IPAddress string
	UserAgent string
}

// WithRequestMetadata returns a copy of ctx carrying meta.
func WithRequestMetadata(ctx context.Context, meta RequestMetadata) context.Context {
	return context.WithValue(ctx, requestMetadataKey{}, meta)
}

// RequestMetadataFromContext returns the RequestMetadata stored in ctx, or an
// empty struct if none is set.
func RequestMetadataFromContext(ctx context.Context) RequestMetadata {
	meta, _ := ctx.Value(requestMetadataKey{}).(RequestMetadata)
	return meta
}

// SanitizeUserAgent strips control characters and truncates ua to at most
// MaxUserAgentRunes Unicode code points.
func SanitizeUserAgent(ua string) string {
	var b strings.Builder
	count := 0
	for _, r := range ua {
		if unicode.IsControl(r) {
			continue
		}
		if count >= MaxUserAgentRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

// ClientIP extracts the client IP from r. By default it returns the host part
// of r.RemoteAddr. When trustProxy is true, it parses valid IP addresses from
// all X-Forwarded-For headers and selects the entry trustedHops from the right.
// Values <= 0 for trustedHops default to 1. If X-Forwarded-For is empty or
// contains fewer than trustedHops valid entries, it falls back to r.RemoteAddr.
func ClientIP(r *http.Request, trustProxy bool, trustedHops int) string {
	if trustProxy {
		if trustedHops <= 0 {
			trustedHops = 1
		}
		var ips []string
		for _, header := range r.Header.Values("X-Forwarded-For") {
			for _, part := range strings.Split(header, ",") {
				candidate := strings.TrimSpace(part)
				if addr, err := netip.ParseAddr(candidate); err == nil {
					ips = append(ips, addr.String())
				}
			}
		}
		if len(ips) >= trustedHops {
			return ips[len(ips)-trustedHops]
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

// RequestMetadataMiddleware stores client IP and sanitized User-Agent in the
// request context.
func RequestMetadataMiddleware(trustProxy bool, trustedHops int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := ClientIP(r, trustProxy, trustedHops)
			if len(ip) > 45 {
				ip = ip[:45]
			}
			meta := RequestMetadata{
				IPAddress: ip,
				UserAgent: SanitizeUserAgent(r.UserAgent()),
			}
			next.ServeHTTP(w, r.WithContext(WithRequestMetadata(r.Context(), meta)))
		})
	}
}

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// WithRequestID returns a copy of ctx carrying id.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestIDFromContext returns the request ID stored in ctx, or an empty
// string if none is set.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID ensures every request has an identifier. A safe incoming
// X-Request-ID value is preserved; otherwise a new UUID is generated. The ID
// is echoed on the response header and stored in the request context.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !validRequestID.MatchString(id) {
			id = uuid.NewString()
		}
		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
	})
}

// AccessLog logs one structured record per completed HTTP request. Query
// strings are intentionally omitted so OAuth codes and search terms are never
// written to logs.
func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := &responseWriter{ResponseWriter: w}
			next.ServeHTTP(rw, r)

			status := rw.statusCode()
			level := slog.LevelInfo
			switch {
			case status >= http.StatusInternalServerError:
				level = slog.LevelError
			case status >= http.StatusBadRequest:
				level = slog.LevelWarn
			}

			logger.Log(r.Context(), level, "http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", rw.bytes,
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", RequestIDFromContext(r.Context()),
			)
		})
	}
}

// defaultContentSecurityPolicy allows self-hosted assets and external favicon
// images fetched by BookmarkFavicon while forbidding inline scripts and framing.
const defaultContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' http: https: data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'"

// SecurityHeaders sets defensive HTTP response headers on every response.
// Strict-Transport-Security is emitted only when the request arrived over HTTPS
// (either directly via TLS or, when trustProxy is true, via X-Forwarded-Proto).
func SecurityHeaders(trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			h.Set("Content-Security-Policy", defaultContentSecurityPolicy)
			if isHTTPSRequest(r, trustProxy) {
				h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// isHTTPSRequest reports whether r was received over HTTPS, matching the
// X-Forwarded-Proto parsing rules in internal/auth/csrf.go. Multi-proxy
// deployments are expected to normalize X-Forwarded-Proto at the trusted proxy.
func isHTTPSRequest(r *http.Request, trustProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	if !trustProxy {
		return false
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		first, _, _ := strings.Cut(proto, ",")
		return strings.EqualFold(strings.TrimSpace(first), "https")
	}
	return false
}

// MaxBodyBytes wraps r.Body with http.MaxBytesReader so handlers reject
// oversized payloads before buffering them into memory.
func MaxBodyBytes(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Recover catches panics from downstream handlers, logs them with a stack
// trace, and writes a 500 JSON error response when headers have not yet been
// sent. http.ErrAbortHandler is re-panicked as required by net/http.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rw, ok := w.(*responseWriter)
			if !ok {
				rw = &responseWriter{ResponseWriter: w}
			}
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				logger.ErrorContext(r.Context(), "panic recovered",
					"request_id", RequestIDFromContext(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
				if !rw.wroteHeader {
					WriteError(r.Context(), rw, http.StatusInternalServerError, "internal_error", "internal server error")
				}
			}()
			next.ServeHTTP(rw, r)
		})
	}
}

type responseWriter struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (rw *responseWriter) WriteHeader(code int) {
	if rw.wroteHeader {
		return
	}
	rw.status = code
	rw.wroteHeader = true
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(p []byte) (int, error) {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	n, err := rw.ResponseWriter.Write(p)
	rw.bytes += n
	return n, err
}

func (rw *responseWriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

func (rw *responseWriter) statusCode() int {
	if !rw.wroteHeader {
		return http.StatusOK
	}
	return rw.status
}
