package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// Managed mode uses a separate database. Anonymous notes never acquire an owner by guessing a slug.
type manager struct {
	*app
	adminName string
	defaults  policy
	ipv6      func(bool) error
	v6        bool
}
type policy struct {
	Scope    string   `json:"scope"`
	Members  []string `json:"members"`
	Edit     bool     `json:"edit"`
	TTL      int64    `json:"ttl"`
	Sliding  bool     `json:"sliding"`
	Until    int64    `json:"until"`
	Lifetime int64    `json:"lifetime"`
}
type access struct {
	policy
	Owner     string `json:"owner"`
	Token     string `json:"token,omitempty"`
	Protected bool   `json:"protected"`
	Version   int64  `json:"version"`
}
type operation struct {
	request
	User, Token, NewPassword                 string
	Policy                                   policy
	Disabled, Remember, IPv6, Confirm, Renew bool
	Version                                  int64
}

var accountName = regexp.MustCompile(`^[a-zA-Z0-9_\-\p{Han}]{1,32}$`)
var publicKey = regexp.MustCompile("^[a-f0-9]{48}$")

func validPassword(s string) bool { return len(s) >= 8 && len(s) <= 72 && strings.TrimSpace(s) != "" }
func startManaged(a *app, name, password string) (*manager, error) {

	m := &manager{app: a, defaults: policy{Scope: "private", TTL: 86400, Lifetime: retention}}
	_, e := a.db.Exec(`CREATE TABLE IF NOT EXISTS accounts(name TEXT PRIMARY KEY, pass TEXT NOT NULL, disabled INTEGER NOT NULL DEFAULT 0,pending INTEGER NOT NULL DEFAULT 0, admin INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS registration(id INTEGER PRIMARY KEY, mode TEXT NOT NULL);
 INSERT OR IGNORE INTO registration VALUES(1,'review');
 CREATE TABLE IF NOT EXISTS permissions(note TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE, owner TEXT NOT NULL REFERENCES accounts(name), policy TEXT NOT NULL, token TEXT UNIQUE, version INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS preferences(id INTEGER PRIMARY KEY, policy TEXT NOT NULL, ipv6 INTEGER NOT NULL DEFAULT 0);
 CREATE INDEX IF NOT EXISTS expiry ON notes(expires);`)
	if e != nil {
		return nil, e
	}
	e = a.db.QueryRow("SELECT name FROM accounts WHERE admin=1").Scan(&m.adminName)
	// Only the explicit install callback supplies a password. Service start and
	// in-place upgrades pass an empty password and never change credentials.
	if e == sql.ErrNoRows || (e == nil && password != "") {
		creating := e == sql.ErrNoRows
		if !creating && name != m.adminName {
			return nil, errors.New("保留数据重装时，请输入原墨签管理员账号")
		}
		if !accountName.MatchString(name) || !validPassword(password) {
			return nil, errors.New("请先配置管理账号与 8–72 字节的密码")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		if creating {
			_, e = a.db.Exec("INSERT INTO accounts(name,pass,admin) VALUES(?,?,1)", name, string(hash))
			m.adminName = name
		} else {
			e = m.updateAccount(name, "UPDATE accounts SET pass=? WHERE name=? AND admin=1", string(hash), name)
		}
	}
	if e != nil {
		return nil, e
	}
	rows, err := a.db.Query("SELECT key,device,agent,until,name FROM devices JOIN accounts USING(name) WHERE disabled=0 AND pending=0 AND until>?", unix())
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		item := &session{grants: map[string]string{}}
		if err := rows.Scan(&k, &item.device, &item.agent, &item.until, &item.user); err != nil {
			rows.Close()
			return nil, err
		}
		a.sessions[k] = item
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var raw string
	e = a.db.QueryRow("SELECT policy,ipv6 FROM preferences WHERE id=1").Scan(&raw, &m.v6)
	if e == sql.ErrNoRows {
		return m, nil
	}
	if e != nil {
		return nil, e
	}
	return m, json.Unmarshal([]byte(raw), &m.defaults)
}
func (m *manager) persistDefaults(p policy, enabled bool) error {
	b, _ := json.Marshal(p)
	_, err := m.db.Exec("INSERT OR REPLACE INTO preferences VALUES(1,?,?)", string(b), enabled)
	if err == nil {
		m.defaults = p
		m.v6 = enabled
	}
	return err
}
func (m *manager) permission(id string) (ac access, err error) {
	var raw string
	err = m.db.QueryRow("SELECT owner,policy,coalesce(token,''),version FROM permissions WHERE note=?", id).Scan(&ac.Owner, &raw, &ac.Token, &ac.Version)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &ac.policy)
	}
	return
}
func (m *manager) validPolicy(p policy) bool {
	const max = 10 * 365 * 86400
	if p.TTL < 0 || p.TTL > max || p.Lifetime < 0 || p.Lifetime > max || len(p.Members) > 100 {
		return false
	}
	switch p.Scope {
	case "private", "public":
		return !p.Edit
	case "users":
		return true
	case "selected":
		if len(p.Members) == 0 {
			return false
		}
		for _, name := range p.Members {
			var ok int
			if m.db.QueryRow("SELECT 1 FROM accounts WHERE name=? AND disabled=0 AND pending=0", name).Scan(&ok) != nil {
				return false
			}
		}
		return true
	}
	return false
}
func deadline(ttl int64) int64 {
	if ttl == 0 {
		return 0
	}
	return unix() + ttl
}
func (m *manager) create(user string) (string, error) {
	// Caller holds the application mutex. Missing permission records always deny access.
	var slug string
	for _, width := range []int{4, 5} {
		var e error
		slug, e = m.available(width, unix())
		if e != nil {
			return "", e
		}
		if slug != "" && slug != "admin" && slug != "login" {
			break
		}
	}
	if slug == "" || slug == "admin" || slug == "login" {
		return "", errors.New("暂无可用地址")
	}
	p := m.defaults
	if !m.validPolicy(p) {
		p.Scope = "private"
		p.Edit = false
		p.Members = nil
	}
	if p.Scope != "private" {
		p.Until = deadline(p.TTL)
	}
	raw, _ := json.Marshal(p)
	var token any
	if p.Scope == "public" {
		token = random()
	}
	tx, e := m.db.Begin()
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("DELETE FROM notes WHERE slug=? AND expires>0 AND expires<=?", slug, unix()); e != nil {
		return "", e
	}
	id := random()
	if _, e = tx.Exec("INSERT INTO notes VALUES(?,?,'private','','text','','',1,?,?,0,0,0)", id, slug, deadline(p.Lifetime), unix()); e != nil {
		return "", e
	}
	if _, e = tx.Exec("INSERT INTO permissions VALUES(?,?,?,?,1)", id, user, string(raw), token); e != nil {
		return "", e
	}
	return slug, tx.Commit()
}
func (ac access) rights(user string) (read, write bool) {
	if user == "" {
		return false, false
	}
	if user == ac.Owner {
		return true, true
	}
	if ac.Until > 0 && ac.Until <= unix() {
		return false, false
	}
	read = ac.Scope == "users"
	if ac.Scope == "selected" {
		for _, v := range ac.Members {
			if v == user {
				read = true
				break
			}
		}
	}
	return read, read && ac.Edit
}
func (m *manager) identity(r *http.Request) (*session, string) {
	c, e := r.Cookie("inknote_managed")
	if e != nil {
		return nil, ""
	}
	hash := sessionKey(c.Value)
	s := m.sessions[hash]
	if s == nil || s.until <= unix() {
		return nil, ""
	}
	return s, hash
}
func (m *manager) newSession(w http.ResponseWriter, r *http.Request, user string, remember bool) *session {
	if len(m.sessions) >= 10000 {
		fail(w, 503, "会话已满")
		return nil
	}
	_, old := m.identity(r)
	if !m.forget(w, old) {
		return nil
	}
	lifetime := 86400
	if remember {
		lifetime *= 30
	}
	s := &session{user: user, device: random(), agent: r.UserAgent(), until: deadline(int64(lifetime)), grants: map[string]string{}}
	key := random()
	digest := sessionKey(key)
	if remember && user != "" {
		if _, err := m.db.Exec("INSERT INTO devices VALUES(?,?,?,?,?)", digest, user, s.device, s.agent, s.until); err != nil {
			problem(w, err)
			return nil
		}
	}
	m.sessions[digest] = s
	http.SetCookie(w, &http.Cookie{Name: "inknote_managed", Value: key, Path: "/", HttpOnly: true, Secure: secureRequest(r), SameSite: http.SameSiteLaxMode, MaxAge: lifetime})
	return s
}
func (m *manager) verify(w http.ResponseWriter, r *http.Request, hash, pw string) bool {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	t := m.tries[ip]
	if t.until <= unix() {
		t = attempts{unix() + 60, 0}
	}
	if t.n >= 12 {
		fail(w, 429, "尝试过多，请稍后再试")
		return false
	}
	t.n++
	m.tries[ip] = t
	if hash == "" || len(pw) > 72 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) != nil {
		fail(w, 401, "账号或密码不正确")
		return false
	}
	delete(m.tries, ip)
	return true
}
func (m *manager) handlerManaged() http.Handler {
	ui, _ := fs.Sub(assets, "dist")
	static := http.FileServer(http.FS(ui))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		path := r.URL.Path
		if path == "/healthz" {
			w.Write([]byte("ok"))
			return
		}
		if path == "/api" {
			m.handle(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			http.NotFound(w, r)
			return
		}
		if path == "/logo.png" || strings.HasPrefix(path, "/assets/") {
			static.ServeHTTP(w, r)
			return
		}
		if path != "/" && path != "/admin" && path != "/login" && path != "/register" && !(strings.HasPrefix(path, "/s/") && publicKey.MatchString(strings.TrimPrefix(path, "/s/"))) && !quickSlug.MatchString(strings.TrimPrefix(path, "/")) {
			http.NotFound(w, r)
			return
		}
		data, e := fs.ReadFile(ui, "managed.html")
		if e != nil {
			http.Error(w, "未构建前端", 500)
			return
		}
		setPageCookie(w, r)
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	})
}
func (m *manager) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("X-InkNote") != "1" {
		fail(w, 403, "请从墨签页面操作")
		return
	}
	if !validBrowserSource(r) {
		fail(w, 403, "无法验证页面来源，请允许本站 Cookie 后刷新重试，或通过 NAS 内网地址访问。")
		return
	}
	var q operation
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&q) != nil {
		fail(w, 400, "请求无效")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, k := m.identity(r)
	user := ""
	if s != nil {
		user = s.user
	}
	admin := user != "" && user == m.adminName
	switch q.Op {
	case "registration", "register":
		m.registration(w, r, q, admin)
		return
	case "login":
		var hash string
		m.db.QueryRow("SELECT pass FROM accounts WHERE name=? AND disabled=0 AND pending=0", q.User).Scan(&hash)
		if !m.verify(w, r, hash, q.Password) || m.newSession(w, r, q.User, q.Remember) == nil {
			return
		}
		respond(w, 200, true)
		return
	case "logout":
		if !m.forget(w, k) {
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "inknote_managed", Path: "/", HttpOnly: true, MaxAge: -1})
		respond(w, 200, true)
		return
	case "public", "publicUnlock":
		m.public(w, r, s, q)
		return
	}
	if user == "" {
		fail(w, 401, "请先登录")
		return
	}
	switch q.Op {
	case "changePassword":
		var hash string
		if err := m.db.QueryRow("SELECT pass FROM accounts WHERE name=?", user).Scan(&hash); err != nil {
			problem(w, err)
			return
		}
		if !m.verify(w, r, hash, q.Password) {
			return
		}
		if !validPassword(q.NewPassword) {
			fail(w, 400, "新密码须为 8–72 字节")
			return
		}
		encoded, err := bcrypt.GenerateFromPassword([]byte(q.NewPassword), bcrypt.DefaultCost)
		if err != nil {
			problem(w, err)
			return
		}
		if err = m.updateAccount(user, "UPDATE accounts SET pass=? WHERE name=?", string(encoded), user); err != nil {
			problem(w, err)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "inknote_managed", Path: "/", HttpOnly: true, MaxAge: -1})
		respond(w, 200, true)
		return
	case "me":
		respond(w, 200, obj{"user": user, "admin": admin})
		return
	case "create":
		slug, e := m.create(user)
		if e != nil {
			problem(w, e)
			return
		}
		respond(w, 200, obj{"slug": slug})
		return
	case "list", "accounts", "user", "defaults", "network", "sessions", "revokeSession":
		m.manage(w, q, user, admin, k)
		return
	}
	if !quickSlug.MatchString(q.Slug) {
		fail(w, 400, "无效地址")
		return
	}
	n, e := m.load(q.Slug)
	if e != nil || n.Deleted != 0 {
		fail(w, 404, "便签不存在或无权访问")
		return
	}
	ac, e := m.permission(n.ID)
	if e != nil {
		fail(w, 404, "便签不存在或无权访问")
		return
	}
	owner := user == ac.Owner
	if q.Op == "revokeShare" && admin && q.Confirm {
		// Admins may end a share, but cannot grant access to another user's note.
		m.configure(w, operation{request: request{Op: "settings", ID: q.ID}, Version: q.Version, Policy: policy{Scope: "private", TTL: ac.TTL, Lifetime: ac.Lifetime}}, n, ac)
		return
	}
	if q.Op == "settings" || q.Op == "policy" || q.Op == "delete" {
		if !owner {
			fail(w, 403, "无权管理此便签")
			return
		}
		m.configure(w, q, n, ac)
		return
	}
	read, write := ac.rights(user)
	if !read {
		fail(w, 404, "便签不存在或无权访问")
		return
	}
	if q.ID != "" && q.ID != n.ID {
		fail(w, 410, "便签已失效")
		return
	}
	if !owner && n.Hash != "" && s.grants[n.ID] != n.Hash {
		if q.Op != "unlock" {
			fail(w, 423, "需要分享密码")
			return
		}
		if !m.verify(w, r, n.Hash, q.Password) {
			return
		}
		s.grants[n.ID] = n.Hash
		respond(w, 200, true)
		return
	}
	if q.Op == "get" {
		result := obj{"owner": owner, "writable": write, "id": n.ID, "rev": n.Rev, "expires": n.Expires, "scope": ac.Scope, "until": ac.Until, "version": ac.Version, "user": user}
		if q.ID == n.ID && q.Rev == n.Rev && q.Version == ac.Version {
			result["unchanged"] = true
		} else {
			result["text"] = n.Text
			result["lang"] = quickFormat(n.Lang)
			if write {
				result["state"] = n.State
			}
		}
		respond(w, 200, result)
		return
	}
	if q.Op != "save" || !write {
		fail(w, 403, "没有编辑权限")
		return
	}
	if n.ID != q.ID || q.Rev != n.Rev || q.Version != ac.Version {
		fail(w, 409, "便签已变更")
		return
	}
	m.writeManaged(w, q, n, ac)
}

func (m *manager) public(w http.ResponseWriter, r *http.Request, s *session, q operation) {
	if !publicKey.MatchString(q.Token) {
		fail(w, 404, "链接无效或已过期")
		return
	}
	var slug string
	err := m.db.QueryRow("SELECT slug FROM notes JOIN permissions ON notes.id=permissions.note WHERE token=?", q.Token).Scan(&slug)
	if err != nil {
		fail(w, 404, "链接无效或已过期")
		return
	}
	n, e := m.load(slug)
	if e != nil || n.Deleted != 0 {
		fail(w, 404, "链接无效或已过期")
		return
	}
	ac, e := m.permission(n.ID)
	if e != nil || ac.Scope != "public" || (ac.Until != 0 && ac.Until <= unix()) {
		fail(w, 404, "链接无效或已过期")
		return
	}
	if n.Hash != "" && (s == nil || s.grants[n.ID] != n.Hash) {
		if q.Op != "publicUnlock" {
			fail(w, 423, "请输入分享密码")
			return
		}
		if !m.verify(w, r, n.Hash, q.Password) {
			return
		}
		if s == nil {
			s = m.newSession(w, r, "", false)
			if s == nil {
				return
			}
		}
		s.grants[n.ID] = n.Hash
	}
	respond(w, 200, obj{"text": n.Text, "lang": quickFormat(n.Lang), "until": ac.Until, "expires": n.Expires, "updated": n.Updated})
}

func (m *manager) writeManaged(w http.ResponseWriter, q operation, n note, ac access) {
	if len(q.Text) > 512<<10 || len(q.State) > 3<<20 || q.State == "" {
		fail(w, 413, "正文或同步数据过大")
		return
	}
	if _, e := base64.StdEncoding.DecodeString(q.State); e != nil {
		fail(w, 400, "同步数据无效")
		return
	}
	lang := q.Lang
	if lang == "" {
		lang = quickFormat(n.Lang)
	}
	if lang != "auto" && !languages[lang] {
		fail(w, 400, "不支持此格式")
		return
	}
	if n.Text != q.Text || quickFormat(n.Lang) != lang {
		switch lang {
		case "auto":
			lang = "text"
		case "text":
			lang = "quick:text"
		}
		n.Expires = deadline(ac.Lifetime)
		n.Rev++
		tx, e := m.db.Begin()
		if e != nil {
			problem(w, e)
			return
		}
		defer tx.Rollback()
		_, e = tx.Exec("UPDATE notes SET body=?,state=?,lang=?,rev=?,updated=?,expires=? WHERE id=?", q.Text, q.State, lang, n.Rev, unix(), n.Expires, n.ID)
		if e == nil && ac.Scope != "private" && ac.Sliding && ac.TTL > 0 && ac.Until > unix() {
			ac.Until = deadline(ac.TTL)
			b, _ := json.Marshal(ac.policy)
			_, e = tx.Exec("UPDATE permissions SET policy=? WHERE note=?", string(b), n.ID)
		}
		if e == nil {
			e = tx.Commit()
		}
		if e != nil {
			problem(w, e)
			return
		}
	}
	respond(w, 200, obj{"id": n.ID, "rev": n.Rev, "version": ac.Version, "expires": n.Expires})
}

func (m *manager) configure(w http.ResponseWriter, q operation, n note, ac access) {
	ac.Protected = n.Hash != ""
	if q.Op == "policy" {
		respond(w, 200, ac)
		return
	}
	if q.ID != n.ID || q.Version != ac.Version {
		fail(w, 409, "设置已变更，请重新打开")
		return
	}
	if q.Op == "delete" {
		if !q.Confirm {
			fail(w, 400, "请确认删除")
			return
		}
		_, err := m.db.Exec("DELETE FROM notes WHERE id=?", n.ID)
		if err != nil {
			problem(w, err)
			return
		}
		respond(w, 200, true)
		return
	}
	p := q.Policy
	if !m.validPolicy(p) {
		fail(w, 400, "请检查权限、时间和所选用户")
		return
	}
	if p.Scope != "selected" {
		p.Members = nil
	}
	if p.Scope == "private" {
		p.Until = 0
		q.RemovePassword = true
		q.Password = ""
	} else if q.Renew || p.TTL != ac.TTL || p.Scope != ac.Scope {
		p.Until = deadline(p.TTL)
	} else {
		p.Until = ac.Until
	}
	if p.TTL == 0 {
		p.Sliding = false
	}
	if q.RemovePassword {
		n.Hash = ""
	}
	if q.Password != "" {
		if len(q.Password) < 4 || len(q.Password) > 72 || strings.TrimSpace(q.Password) == "" {
			fail(w, 400, "分享密码须为 4–72 字节")
			return
		}
		h, e := bcrypt.GenerateFromPassword([]byte(q.Password), bcrypt.DefaultCost)
		if e != nil {
			problem(w, e)
			return
		}
		n.Hash = string(h)
	}
	if p.Lifetime != ac.Lifetime {
		n.Expires = deadline(p.Lifetime)
	}
	var token any
	if p.Scope == "public" {
		if ac.Token == "" || q.Renew || ac.Until > 0 && ac.Until <= unix() {
			ac.Token = random()
		}
		token = ac.Token
	} else {
		ac.Token = ""
	}
	ac.policy = p
	ac.Version++
	ac.Protected = n.Hash != ""
	b, _ := json.Marshal(p)
	tx, e := m.db.Begin()
	if e != nil {
		problem(w, e)
		return
	}
	defer tx.Rollback()
	_, e = tx.Exec("UPDATE notes SET hash=?,expires=? WHERE id=?", n.Hash, n.Expires, n.ID)
	if e == nil {
		_, e = tx.Exec("UPDATE permissions SET policy=?,version=?,token=? WHERE note=?", string(b), ac.Version, token, n.ID)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		problem(w, e)
		return
	}
	for _, s := range m.sessions {
		delete(s.grants, n.ID)
	}
	respond(w, 200, ac)
}

func (m *manager) manage(w http.ResponseWriter, q operation, user string, admin bool, key string) {
	switch q.Op {
	case "list":
		rows, e := m.db.Query(`SELECT n.slug,n.id,n.updated,n.expires,n.hash!='',p.owner,p.policy,p.version,CASE WHEN p.owner=? THEN substr(n.body,1,90) ELSE '' END
   FROM notes n JOIN permissions p ON p.note=n.id WHERE (p.owner=? OR ?) AND (n.expires=0 OR n.expires>?) ORDER BY n.updated DESC`, user, user, admin, unix())
		if e != nil {
			problem(w, e)
			return
		}
		defer rows.Close()
		list := []obj{}
		for rows.Next() {
			var slug, id, owner, raw, preview string
			var updated, expires, ver int64
			var locked bool
			var p policy
			if e = rows.Scan(&slug, &id, &updated, &expires, &locked, &owner, &raw, &ver, &preview); e != nil {
				problem(w, e)
				return
			}
			if e = json.Unmarshal([]byte(raw), &p); e != nil {
				problem(w, e)
				return
			}
			list = append(list, obj{"slug": slug, "id": id, "updated": updated, "expires": expires, "protected": locked, "owner": owner, "policy": p, "version": ver, "preview": preview})
		}
		if e = rows.Err(); e != nil {
			problem(w, e)
			return
		}
		respond(w, 200, list)
		return
	case "accounts":
		rows, e := m.db.Query("SELECT name,disabled,pending,admin FROM accounts WHERE (disabled=0 AND pending=0) OR ? ORDER BY admin DESC,name", admin)
		if e != nil {
			problem(w, e)
			return
		}
		defer rows.Close()
		list := []obj{}
		for rows.Next() {
			var name string
			var off, pending, root bool
			if e = rows.Scan(&name, &off, &pending, &root); e != nil {
				problem(w, e)
				return
			}
			list = append(list, obj{"user": name, "disabled": off, "pending": pending, "admin": root})
		}
		respond(w, 200, list)
		return
	}
	if !admin {
		fail(w, 403, "仅管理员可操作")
		return
	}
	switch q.Op {
	case "user":
		if !accountName.MatchString(q.User) || q.User == m.adminName {
			fail(w, 400, "账号无效或受保护")
			return
		}
		var e error
		switch q.Mode {
		case "create", "reset":
			if !validPassword(q.Password) {
				fail(w, 400, "请使用 8–72 字节密码")
				return
			}
			h, err := bcrypt.GenerateFromPassword([]byte(q.Password), bcrypt.DefaultCost)
			if err != nil {
				problem(w, err)
				return
			}
			if q.Mode == "create" {
				_, e = m.db.Exec("INSERT INTO accounts(name,pass) VALUES(?,?)", q.User, string(h))
			} else {
				e = m.updateAccount(q.User, "UPDATE accounts SET pass=? WHERE name=? AND pending=0", string(h), q.User)
			}
		case "approve":
			e = m.updateAccount(q.User, "UPDATE accounts SET pending=0 WHERE name=? AND pending=1", q.User)
		case "reject":
			e = m.updateAccount(q.User, "DELETE FROM accounts WHERE name=? AND pending=1", q.User)
		case "disable":
			e = m.updateAccount(q.User, "UPDATE accounts SET disabled=? WHERE name=?", q.Disabled, q.User)
		default:
			fail(w, 400, "未知操作")
			return
		}
		if e != nil {
			fail(w, 409, "账号已存在或修改失败")
			return
		}
		respond(w, 200, true)
	case "defaults":
		if q.Mode == "set" {
			p := q.Policy
			p.Until = 0
			if !m.validPolicy(p) || p.Scope == "public" && !q.Confirm {
				fail(w, 400, "请检查默认设置，公开分享须确认")
				return
			}
			if e := m.persistDefaults(p, m.v6); e != nil {
				problem(w, e)
				return
			}
		}
		respond(w, 200, obj{"policy": m.defaults, "ipv6": m.v6})
	case "network":
		if m.ipv6 == nil || q.IPv6 && !q.Confirm {
			fail(w, 400, "开启前请确认公网暴露风险")
			return
		}
		if err := m.ipv6(q.IPv6); err != nil {
			fail(w, 400, "IPv6 端口无法监听")
			return
		}
		if e := m.persistDefaults(m.defaults, q.IPv6); e != nil {
			m.ipv6(m.v6)
			problem(w, e)
			return
		}
		respond(w, 200, m.v6)
	case "sessions":
		list := []obj{}
		for id, s := range m.sessions {
			if s.user != "" && s.until > unix() {
				list = append(list, obj{"user": s.user, "id": s.device, "until": s.until, "current": id == key, "agent": s.agent})
			}
		}
		respond(w, 200, list)
	case "revokeSession":
		for id, s := range m.sessions {
			if q.ID != "" && s.device == q.ID && id != key {
				if !m.forget(w, id) {
					return
				}
			}
		}
		respond(w, 200, true)
	}
}

func sessionKey(raw string) string {
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}
func (m *manager) forget(w http.ResponseWriter, k string) bool {
	if k == "" {
		return true
	}
	if _, err := m.db.Exec("DELETE FROM devices WHERE key=?", k); err != nil {
		problem(w, err)
		return false
	}
	delete(m.sessions, k)
	return true
}
func (m *manager) registration(w http.ResponseWriter, r *http.Request, q operation, admin bool) {
	var mode string
	if e := m.db.QueryRow("SELECT mode FROM registration WHERE id=1").Scan(&mode); e != nil {
		problem(w, e)
		return
	}
	if q.Op == "registration" {
		if q.Mode != "" {
			if !admin {
				fail(w, 403, "仅管理员可设置注册方式")
				return
			}
			if q.Mode != "closed" && q.Mode != "open" && q.Mode != "review" {
				fail(w, 400, "无效的注册方式")
				return
			}
			if _, e := m.db.Exec("UPDATE registration SET mode=? WHERE id=1", q.Mode); e != nil {
				problem(w, e)
				return
			}
			mode = q.Mode
		}
		respond(w, 200, obj{"mode": mode})
		return
	}
	if mode != "review" && mode != "open" {
		fail(w, 403, "管理员已关闭注册")
		return
	}
	if !accountName.MatchString(q.User) || !validPassword(q.Password) {
		fail(w, 400, "账号须为 1–32 个汉字、字母、数字、下划线或短横线，密码为 8–72 字节")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	key := "register:" + ip
	t := m.tries[key]
	if t.until <= unix() {
		t = attempts{unix() + 3600, 0}
	}
	if t.n >= 10 {
		fail(w, 429, "注册过于频繁，请稍后再试")
		return
	}
	t.n++
	m.tries[key] = t
	hash, e := bcrypt.GenerateFromPassword([]byte(q.Password), bcrypt.DefaultCost)
	if e != nil {
		problem(w, e)
		return
	}
	res, e := m.db.Exec("INSERT OR IGNORE INTO accounts(name,pass,pending) VALUES(?,?,?)", q.User, string(hash), mode == "review")
	if e != nil {
		problem(w, e)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "该账号不可用，请换一个")
		return
	}
	respond(w, 200, obj{"pending": mode == "review"})
}

// Make account changes and revocation of remembered devices atomic across restarts.
func (m *manager) updateAccount(user, query string, args ...any) error {
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("账号状态已变化")
	}
	if _, err = tx.Exec("DELETE FROM devices WHERE name=?", user); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for id, s := range m.sessions {
		if s.user == user {
			delete(m.sessions, id)
		}
	}
	return nil
}
