package web

import (
	_ "embed"
	"net/http"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

//go:embed portal.html
var portal string

func RegisterPortal(mux *http.ServeMux, identity *auth.Auth) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, ok := identity.FromRequest(r); !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(portal))
	})
}
