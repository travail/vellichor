package auth

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/travail/vellichor/backend/internal/httpmw"
)

// CSRFMiddleware rejects cross-site state-changing requests (POST, PUT, PATCH,
// DELETE) using Fetch Metadata (Sec-Fetch-Site) and full-origin comparison
// against allowedOrigins (or the request's own origin when allowedOrigins is empty).
func CSRFMiddleware(allowedOrigins []string, trustProxy bool, next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if norm := normalizeOrigin(o); norm != "" {
			allowed[norm] = struct{}{}
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			next.ServeHTTP(w, r)
			return
		}

		if shouldBypassCSRFForBearer(r) {
			next.ServeHTTP(w, r)
			return
		}

		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			writeForbidden(w, r)
			return
		}

		originHeader := strings.TrimSpace(r.Header.Get("Origin"))
		if originHeader != "" {
			if strings.EqualFold(originHeader, "null") {
				writeForbidden(w, r)
				return
			}
			origin := normalizeOrigin(originHeader)
			if origin == "" || !isAllowedOrigin(origin, allowed, r, trustProxy) {
				writeForbidden(w, r)
				return
			}
			next.ServeHTTP(w, r)
			return
		}

		refererHeader := strings.TrimSpace(r.Header.Get("Referer"))
		if refererHeader != "" {
			origin := normalizeOrigin(refererHeader)
			if origin == "" || !isAllowedOrigin(origin, allowed, r, trustProxy) {
				writeForbidden(w, r)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isAllowedOrigin(origin string, allowed map[string]struct{}, r *http.Request, trustProxy bool) bool {
	if len(allowed) > 0 {
		_, ok := allowed[origin]
		return ok
	}
	return origin == requestOrigin(r, trustProxy)
}

func requestOrigin(r *http.Request, trustProxy bool) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if trustProxy {
		if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
			first, _, _ := strings.Cut(proto, ",")
			if s := strings.ToLower(strings.TrimSpace(first)); s == "http" || s == "https" {
				scheme = s
			}
		}
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	return normalizeOrigin(scheme + "://" + host)
}

func normalizeOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return scheme + "://" + strings.ToLower(u.Host)
}

func shouldBypassCSRFForBearer(r *http.Request) bool {
	if !isBearerCSRFExemptPath(r.URL.Path) {
		return false
	}
	if hasAnySessionCookie(r) {
		return false
	}
	return hasNonEmptyBearerAuth(r.Header.Get("Authorization"))
}

func isBearerCSRFExemptPath(path string) bool {
	return path == "/api/bookmarks" || strings.HasPrefix(path, "/api/bookmarks/")
}

func hasAnySessionCookie(r *http.Request) bool {
	for _, name := range []string{AccessCookieName, RefreshCookieName, OAuthStateCookieName} {
		if _, err := r.Cookie(name); err == nil {
			return true
		}
	}
	return false
}

func hasNonEmptyBearerAuth(header string) bool {
	if len(header) < len("Bearer ") {
		return false
	}
	if !strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
		return false
	}
	return strings.TrimSpace(header[len("Bearer "):]) != ""
}

func writeForbidden(w http.ResponseWriter, r *http.Request) {
	httpmw.WriteError(r.Context(), w, http.StatusForbidden, "csrf_forbidden", "cross-site request forbidden")
}
