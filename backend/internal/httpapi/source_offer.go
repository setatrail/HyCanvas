package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
)

func mountSourceOffer(r chi.Router, archive string) string {
	u, err := url.Parse(archive)
	if err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(archive, "<>\r\n") {
		return ""
	}
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				w.Header().Add("Link", "<"+u.String()+">; rel=\"source\"")
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/api/source", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, u.String(), http.StatusTemporaryRedirect)
	})
	return u.String()
}
