package web

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"html/template"
	"net/http"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

//go:embed portal.html
var portal string

//go:embed disposition.html
var dispositionPage string

var (
	portalPage          = template.Must(template.New("portal").Parse(portal))
	dispositionTemplate = template.Must(template.New("disposition").Parse(dispositionPage))
)

func RegisterPortal(mux *http.ServeMux, identity *auth.Auth, operators map[string]bool) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		session, err := identity.ReadSession(r)
		if errors.Is(err, sql.ErrNoRows) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if err != nil {
			http.Error(w, "Session unavailable. Try again.", http.StatusServiceUnavailable)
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
		// Scope browser recovery state to this login without exposing its session ID.
		scope := sha256.Sum256([]byte("disposition:" + session.SessionID))
		_ = dispositionTemplate.Execute(w, hex.EncodeToString(scope[:]))
	})
}
