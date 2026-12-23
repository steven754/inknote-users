package main

import (
	"net/http"
	"net/url"
	"strings"
)

func secureRequest(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// A host-only double-submit cookie, separate from the HttpOnly login cookie.
// Only serve it on HTML navigation; retain it across tabs and page reloads.
func setPageCookie(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("inknote_page"); err == nil && publicKey.MatchString(c.Value) {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "inknote_page", Value: random(), Path: "/", SameSite: http.SameSiteStrictMode, Secure: secureRequest(r)})
}

// A relay can replace Host without changing the origin seen by the browser.
// Never authorize based on X-Forwarded-Host or a suffix of a shared domain.
// The browser must be able to read the page cookie and echo it in a custom
// header. No CORS or preflight handler grants that ability to a foreign site.
func validBrowserSource(r *http.Request) bool {
	site := r.Header.Values("Sec-Fetch-Site")
	if len(site) > 1 || (len(site) == 1 && site[0] != "same-origin") {
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	} // Non-browser clients still require X-InkNote.
	if len(origins) != 1 {
		return false
	}
	u, err := url.Parse(origins[0])
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || origins[0] != u.Scheme+"://"+u.Host {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	c, err := r.Cookie("inknote_page")
	proof := r.Header.Values("X-InkNote-Page")
	return err == nil && len(proof) == 1 && publicKey.MatchString(c.Value) && c.Value == proof[0]
}
