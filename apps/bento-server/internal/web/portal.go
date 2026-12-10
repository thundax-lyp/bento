package web

import (
	_ "embed"
	"html/template"
	"net/http"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

//go:embed portal.html
var portal string

//go:embed disposition.html
var dispositionPage string

var portalPage = template.Must(template.New("portal").Parse(portal))

func RegisterPortal(mux *http.ServeMux, identity *auth.Auth, operators map[string]bool) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		session, ok := identity.FromRequest(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = portalPage.Execute(w, operators[session.MemberID])
	})
	mux.HandleFunc("GET /ops/disposition", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		session, ok := identity.FromRequest(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if !operators[session.MemberID] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(dispositionPage))
	})
}
