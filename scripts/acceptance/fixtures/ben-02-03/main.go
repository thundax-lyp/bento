package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

const launchToken = "ben0203-fixture"

func main() {
	if err := os.MkdirAll("/run/bento", 0700); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("/run/bento/launch-token", []byte(launchToken), 0600); err != nil {
		log.Fatal(err)
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") == launchToken {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-fixture", Value: "launch-confirmed"})
			w.Header().Set("Location", "./")
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		cookie, err := r.Cookie("dsh-auth-fixture")
		if err != nil || cookie.Value != "launch-confirmed" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/stream" {
			stream(w, r)
			return
		}
		_, _ = w.Write([]byte("BEN-02-03 fixture"))
	})
	log.Fatal(http.ListenAndServe(":3080", nil))
}

func stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	controller := http.NewResponseController(w)
	ticks := time.NewTicker(time.Second)
	defer ticks.Stop()
	for {
		if _, err := fmt.Fprintf(w, "data: %d\n\n", time.Now().UnixMilli()); err != nil {
			return
		}
		if err := controller.Flush(); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticks.C:
		}
	}
}
