package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRelaySource(t *testing.T) {
	admin, _, _ := managedClients(t)
	handle := admin.m.handlerManaged()
	page := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://internal:18738/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	handle.ServeHTTP(page, req)
	cookies := page.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("expected a page cookie")
	}
	cookie := cookies[0]
	if cookie.Name != "inknote_page" || cookie.HttpOnly || !cookie.Secure || cookie.Domain != "" || cookie.SameSite != http.SameSiteStrictMode || !publicKey.MatchString(cookie.Value) {
		t.Fatal("invalid page cookie")
	}
	const external = "https://relay.example:8043"
	for _, tc := range []struct {
		name, origin, site, header string
		pageCookie, session        bool
		want                       int
	}{
		{"direct", "http://internal:18738", "", "", false, true, 200},
		{"relay", external, "same-origin", cookie.Value, true, true, 200},
		{"relay without metadata", external, "", cookie.Value, true, true, 200},
		{"page token does not log in", external, "same-origin", cookie.Value, true, false, 401},
		{"untrusted forwarded host", external, "", "", false, true, 403},
		{"no echo", external, "same-origin", "", true, true, 403},
		{"wrong echo", external, "same-origin", random(), true, true, 403},
		{"no cookie", external, "", cookie.Value, false, true, 403},
		{"cross site", external, "cross-site", cookie.Value, true, true, 403},
		{"sibling origin", external, "same-site", cookie.Value, true, true, 403},
		{"opaque", "null", "same-origin", cookie.Value, true, true, 403},
		{"userinfo", "https://user@relay.example", "", cookie.Value, true, true, 403},
		{"path", external + "/admin", "", cookie.Value, true, true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://internal:18738/api", strings.NewReader(`{"op":"me"}`))
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("X-Forwarded-Host", "relay.example:8043")
			r.Header.Set("X-InkNote", "1")
			if tc.site != "" {
				r.Header.Set("Sec-Fetch-Site", tc.site)
			}
			if tc.header != "" {
				r.Header.Set("X-InkNote-Page", tc.header)
			}
			if tc.pageCookie {
				r.AddCookie(cookie)
			}
			if tc.session {
				r.AddCookie(admin.cookie)
			}
			rec := httptest.NewRecorder()
			handle.ServeHTTP(rec, r)
			if rec.Code != tc.want || rec.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("status %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestWizardReinstallAndUpgrade(t *testing.T) {
	dir := t.TempDir()
	admin, initial, reinstall, other := "自选管理员", random(), random(), random()
	a := open(dir)
	defer func() { a.db.Close() }()
	first, err := startManaged(a, admin, initial)
	if err != nil {
		t.Fatal(err)
	}
	c := &mclient{t, first, nil}
	b := &mclient{t, first, nil}
	c.call(200, "login", obj{"user": admin, "password": initial, "remember": true})
	c.call(200, "user", obj{"mode": "create", "user": "member", "password": other})
	b.call(200, "login", obj{"user": "member", "password": other, "remember": true})
	slug := c.call(200, "create", nil)["slug"]
	note := c.call(200, "get", obj{"slug": slug})
	c.call(200, "save", obj{"slug": slug, "id": note["id"], "version": note["version"], "rev": note["rev"], "text": "keep", "state": "YQ=="})
	reopen := func(name, pw string) {
		t.Helper()
		if err := a.db.Close(); err != nil {
			t.Fatal(err)
		}
		a = open(dir)
		m, err := startManaged(a, name, pw)
		if err != nil {
			t.Fatal(err)
		}
		c.m = m
		b.m = m
	}
	reopen("admin", "")
	c.call(200, "me", nil)
	for _, args := range [][2]string{{"member", reinstall}, {admin, "short"}} {
		if _, err := startManaged(a, args[0], args[1]); err == nil {
			t.Fatal("unexpected credential change")
		}
	}
	reopen(admin, reinstall)
	reopen("admin", "")
	c.call(401, "me", nil)
	c.call(401, "login", obj{"user": admin, "password": initial})
	c.call(200, "login", obj{"user": admin, "password": reinstall})
	if c.call(200, "me", nil)["admin"] != true {
		t.Fatal("admin role lost")
	}
	data := c.call(200, "get", obj{"slug": slug})
	if data["id"] != note["id"] || data["text"] != "keep" || data["owner"] != true {
		t.Fatal("note not preserved")
	}
	b.call(200, "me", nil)
	b.call(200, "login", obj{"user": "member", "password": other})
	if b.call(200, "me", nil)["admin"] != false {
		t.Fatal("unexpected role change")
	}
}
