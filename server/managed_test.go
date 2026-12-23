package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mclient struct {
	t      *testing.T
	m      *manager
	cookie *http.Cookie
}

func (c *mclient) call(status int, op string, fields obj) obj {
	c.t.Helper()
	if fields == nil {
		fields = obj{}
	}
	fields["op"] = op
	b, _ := json.Marshal(fields)
	req := httptest.NewRequest("POST", "/api", bytes.NewReader(b))
	req.Header.Set("X-InkNote", "1")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.m.handlerManaged().ServeHTTP(rec, req)
	if rec.Code != status {
		c.t.Fatalf("%s => %d (expected %d): %.90s", op, rec.Code, status, rec.Body.String())
	}
	for _, k := range rec.Result().Cookies() {
		c.cookie = k
	}
	var o obj
	json.Unmarshal(rec.Body.Bytes(), &o)
	return o
}
func managedClients(t *testing.T) (*mclient, *mclient, *mclient) {
	a := open(t.TempDir())
	t.Cleanup(func() { a.db.Close() })
	m, e := startManaged(a, "admin", "private-test-11")
	if e != nil {
		t.Fatal(e)
	}
	root, b, guest := &mclient{t, m, nil}, &mclient{t, m, nil}, &mclient{t, m, nil}
	root.call(200, "login", obj{"user": "admin", "password": "private-test-11"})
	root.call(200, "user", obj{"user": "alice", "mode": "create", "password": "private-test-22"})
	b.call(200, "login", obj{"user": "alice", "password": "private-test-22"})
	return root, b, guest
}
func TestManagedRoles(t *testing.T) {
	a, b, g := managedClients(t)
	slug := a.call(200, "create", nil)["slug"].(string)
	n := a.call(200, "get", obj{"slug": slug})
	data := obj{"slug": slug, "id": n["id"], "rev": 1, "version": 1, "state": "YQ==", "text": "private"}
	for _, op := range []string{"create", "list", "get", "save", "settings", "policy", "delete", "export", "history", "user", "sessions", "network"} {
		g.call(401, op, data)
	}
	b.call(404, "get", data)
	b.call(404, "save", data)
	b.call(403, "policy", data)
	b.call(403, "user", data)
	a.call(200, "save", data)
	rules := policy{Scope: "public", TTL: 3600, Lifetime: retention, Edit: true}
	data["policy"] = rules
	a.call(400, "settings", data)
	rules.Edit = false
	data["policy"] = rules
	data["password"] = "guest-code"
	ac := a.call(200, "settings", data)
	token := ac["token"].(string)
	if len(token) != 48 {
		t.Fatal("bad link")
	}
	b.call(404, "get", obj{"slug": slug})
	g.call(404, "public", obj{"token": slug})
	g.call(423, "public", obj{"token": token})
	g.call(401, "publicUnlock", obj{"token": token, "password": "bad"})
	pub := g.call(200, "publicUnlock", obj{"token": token, "password": "guest-code"})
	if pub["text"] != "private" || pub["state"] != nil || pub["slug"] != nil || pub["id"] != nil {
		t.Fatal("public fields")
	}
	g.call(401, "save", data)
	data["version"] = ac["version"]
	data["renew"] = true
	data["password"] = ""
	data["removePassword"] = true
	ac = a.call(200, "settings", data)
	g.call(404, "public", obj{"token": token})
	token = ac["token"].(string)
	g.call(200, "public", obj{"token": token})
	data["version"] = ac["version"]
	data["policy"] = policy{Scope: "selected", Members: []string{"alice"}, TTL: 3600, Lifetime: retention}
	ac = a.call(200, "settings", data)
	g.call(404, "public", obj{"token": token})
	view := b.call(200, "get", obj{"slug": slug})
	if view["writable"] != false || view["state"] != nil {
		t.Fatal("expected read only")
	}
	b.call(403, "save", data)
	data["version"] = ac["version"]
	data["policy"] = policy{Scope: "selected", Members: []string{"alice"}, TTL: 3600, Lifetime: retention, Edit: true}
	ac = a.call(200, "settings", data)
	data["rev"] = 2
	data["version"] = ac["version"]
	data["text"] = "changed"
	b.call(200, "save", data)
	b.call(409, "save", data)
	data["policy"] = policy{Scope: "private", Lifetime: retention}
	a.call(200, "settings", data)
	b.call(404, "save", data)
	b.call(404, "get", data)
	a.call(200, "user", obj{"mode": "disable", "user": "alice", "disabled": true})
	b.call(401, "me", nil)
	b.call(401, "login", obj{"user": "alice", "password": "private-test-22"})
}
func TestManagedExpiry(t *testing.T) {
	a, b, _ := managedClients(t)
	for _, sliding := range []bool{true, false} {
		p := policy{Scope: "users", Edit: true, TTL: 3600, Sliding: sliding, Lifetime: retention}
		a.call(200, "defaults", obj{"mode": "set", "policy": p})
		slug := a.call(200, "create", nil)["slug"]
		n := b.call(200, "get", obj{"slug": slug})
		until := unix() + 45
		set := func(v int64) {
			p.Until = v
			raw, _ := json.Marshal(p)
			if _, e := a.m.db.Exec("UPDATE permissions SET policy=? WHERE note=?", string(raw), n["id"]); e != nil {
				t.Fatal(e)
			}
		}
		set(until)
		b.call(200, "save", obj{"slug": slug, "id": n["id"], "version": n["version"], "rev": 1, "text": "edit", "state": "YQ=="})
		ac := a.call(200, "policy", obj{"slug": slug})
		if (int64(ac["until"].(float64)) > until) != sliding {
			t.Fatal("sliding")
		}
		set(unix() - 1)
		b.call(404, "get", obj{"slug": slug})
		if a.call(200, "get", obj{"slug": slug})["text"] != "edit" {
			t.Fatal("owner lost data")
		}
		a.call(200, "delete", obj{"slug": slug, "id": n["id"], "version": ac["version"], "confirm": true})
		a.call(404, "get", obj{"slug": slug})
	}
}
func TestManagedRoutes(t *testing.T) {
	a, _, g := managedClients(t)
	for _, p := range []string{"/events", "/api", "/pad.html", "/index.html", "/managed.html", "/admin/secret"} {
		w := httptest.NewRecorder()
		a.m.handlerManaged().ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code < 400 {
			t.Fatal(p)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api", strings.NewReader(`{"op":"create"}`))
	r.Header.Set("X-InkNote", "1")
	r.Header.Set("Origin", "https://unrelated.invalid")
	r.AddCookie(a.cookie)
	a.m.handlerManaged().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("cross origin")
	}
	g.call(401, "defaults", nil)
	if a.m.v6 {
		t.Fatal("IPv6 must default off")
	}
	a.call(400, "network", obj{"ipv6": true})
}

func TestRegistrationAndApproval(t *testing.T) {
	a, b, g := managedClients(t)
	if g.call(200, "registration", nil)["mode"] != "review" {
		t.Fatal("expected review")
	}
	signup := obj{"user": "小林", "password": random(), "admin": true, "pending": false}
	if g.call(200, "register", signup)["pending"] != true {
		t.Fatal("approval bypassed")
	}
	g.call(409, "register", signup)
	g.call(401, "login", signup)
	b.call(403, "registration", obj{"mode": "open"})
	review := obj{"mode": "approve", "user": "小林"}
	b.call(403, "user", review)
	a.call(200, "user", review)
	a.call(409, "user", review)
	g.call(200, "login", signup)
	if g.call(200, "me", nil)["admin"] != false {
		t.Fatal("unexpected role")
	}
	g.call(403, "user", review)
	g.call(200, "logout", nil)
	g.call(409, "register", obj{"user": "admin", "password": random()})
	g.call(400, "register", obj{"user": "bad user", "password": random()})
	g.call(400, "register", obj{"user": "sam", "password": "short"})
	signup["user"] = "sam"
	g.call(200, "register", signup)
	a.call(200, "user", obj{"mode": "reject", "user": "sam"})
	g.call(401, "login", signup)
	a.call(200, "registration", obj{"mode": "closed"})
	g.call(403, "register", signup)
	a.call(200, "registration", obj{"mode": "open"})
	if g.call(200, "register", signup)["pending"] != false {
		t.Fatal("open mode")
	}
	g.call(200, "login", signup)
	if g.call(200, "me", nil)["admin"] != false {
		t.Fatal("role")
	}
}

func TestRememberedDevice(t *testing.T) {
	dir := t.TempDir()
	password := random()
	a := open(dir)
	defer func() { a.db.Close() }()
	m, err := startManaged(a, "owner", password)
	if err != nil {
		t.Fatal(err)
	}
	c := &mclient{t, m, nil}
	restart := func() {
		t.Helper()
		if err := a.db.Close(); err != nil {
			t.Fatal(err)
		}
		a = open(dir)
		m, err := startManaged(a, "", "")
		if err != nil {
			t.Fatal(err)
		}
		c.m = m
	}
	login := func(remember bool) {
		c.call(200, "login", obj{"user": "owner", "password": password, "remember": remember})
	}
	login(false)
	restart()
	c.call(401, "me", nil)
	login(true)
	key := c.cookie
	if !key.HttpOnly || key.MaxAge != 30*86400 || key.SameSite != http.SameSiteLaxMode {
		t.Fatal("cookie flags")
	}
	var stored string
	if err := a.db.QueryRow("SELECT key FROM devices").Scan(&stored); err != nil || stored != sessionKey(key.Value) {
		t.Fatal("cookie storage")
	}
	restart()
	if c.call(200, "me", nil)["admin"] != true {
		t.Fatal("admin lost")
	}
	c.call(200, "logout", nil)
	c.cookie = key
	restart()
	c.call(401, "me", nil)
	login(true)
	key = c.cookie
	c.cookie = nil
	login(true)
	c.call(401, "changePassword", obj{"password": random(), "newPassword": random()})
	next := random()
	c.call(200, "changePassword", obj{"password": password, "newPassword": next})
	c.cookie = key
	c.call(401, "me", nil)
	restart()
	c.call(401, "me", nil)
	c.call(401, "login", obj{"user": "owner", "password": password})
	password = next
	login(true)
}

func TestOnlyOwnerCanGrant(t *testing.T) {
	root, b, g := managedClients(t)
	slug := b.call(200, "create", nil)["slug"]
	n := b.call(200, "get", obj{"slug": slug})
	rule := obj{"slug": slug, "id": n["id"], "version": n["version"], "confirm": true, "policy": policy{Scope: "public", Lifetime: retention}}
	root.call(404, "get", rule)
	for _, op := range []string{"settings", "policy", "delete"} {
		root.call(403, op, rule)
	}
	shared := b.call(200, "settings", rule)
	rule["version"] = shared["version"]
	pub := obj{"token": shared["token"]}
	g.call(200, "public", pub)
	root.call(200, "revokeShare", rule)
	g.call(404, "public", pub)
	if b.call(200, "get", obj{"slug": slug})["scope"] != "private" {
		t.Fatal("revoke failed")
	}
}
