package main

import (
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed dist
var assets embed.FS
var languages = map[string]bool{"text": true, "markdown": true, "json": true, "yaml": true, "javascript": true, "typescript": true, "html": true, "css": true, "python": true, "sql": true}

type obj map[string]any
type request struct {
	Op, Slug, ID, Password, Mode, Lang, Text, State string
	Rev                                             int64
	RemovePassword                                  bool
}
type note struct {
	ID, Slug, Mode, Hash, Lang, Text, State string
	Rev, Expires, Updated, Deleted          int64
	Once, Star                              bool
}
type session struct {
	user, device, agent string
	until               int64
	grants              map[string]string
}
type attempts struct {
	until int64
	n     int
}
type app struct {
	db       *sql.DB
	mu       sync.Mutex
	sessions map[string]*session
	tries    map[string]attempts
}

func random() string { var b [24]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func unix() int64    { return time.Now().Unix() }
func checkFatal(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func open(dir string) *app {
	checkFatal(os.MkdirAll(dir, 0700))
	db, e := sql.Open("sqlite", filepath.Join(dir, "inknote.db"))
	checkFatal(e)
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON; PRAGMA secure_delete=ON;
 CREATE TABLE IF NOT EXISTS notes(
 id TEXT PRIMARY KEY,slug TEXT UNIQUE NOT NULL,mode TEXT NOT NULL,hash TEXT NOT NULL,lang TEXT NOT NULL,
 body TEXT NOT NULL,state TEXT NOT NULL,rev INTEGER NOT NULL,expires INTEGER NOT NULL,updated INTEGER NOT NULL,
 deleted INTEGER NOT NULL,onceonly INTEGER NOT NULL,star INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS devices(key TEXT PRIMARY KEY, name TEXT NOT NULL, device TEXT NOT NULL, agent TEXT NOT NULL, until INTEGER NOT NULL);`)
	checkFatal(e)
	a := &app{db: db, sessions: map[string]*session{}, tries: map[string]attempts{}}
	a.clean()
	return a
}
func (a *app) clean() {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := unix()
	a.db.Exec("DELETE FROM devices WHERE until<=?", now)
	for k, s := range a.sessions {
		if s.until <= now {
			delete(a.sessions, k)
		}
	}
	for k, s := range a.tries {
		if s.until <= now {
			delete(a.tries, k)
		}
	}
	_, e := a.db.Exec("DELETE FROM notes WHERE (expires>0 AND expires<=?) OR (deleted>0 AND deleted<=?)", now, now-7*86400)
	if e != nil {
		log.Print(e)
	}
}
func (a *app) load(slug string) (n note, e error) {
	e = a.db.QueryRow("SELECT * FROM notes WHERE slug=?", slug).Scan(&n.ID, &n.Slug, &n.Mode, &n.Hash, &n.Lang, &n.Text, &n.State, &n.Rev, &n.Expires, &n.Updated, &n.Deleted, &n.Once, &n.Star)
	if e == nil && n.Expires > 0 && n.Expires <= unix() {
		return note{}, sql.ErrNoRows
	}
	return
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) { respond(w, status, obj{"error": msg}) }
func problem(w http.ResponseWriter, e error) {
	log.Print(e)
	fail(w, 500, "存储操作未完成，请检查磁盘空间")
}
func main() { runManaged() }
