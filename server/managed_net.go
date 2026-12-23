package main

import (
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

func runManaged() {
	dir := os.Getenv("INKNOTE_DATA")
	if dir == "" {
		dir = "./data"
	}
	user := os.Getenv("INKNOTE_ADMIN_USER")
	if user == "" {
		user = "admin"
	}
	a := open(dir)
	if len(os.Args) == 2 && os.Args[1] == "--initialize" {
		data, e := io.ReadAll(io.LimitReader(os.Stdin, 74))
		checkFatal(e)
		if !validPassword(string(data)) || !accountName.MatchString(user) {
			log.Fatal("无效的管理员账号或密码")
		}
		_, e = startManaged(a, user, string(data))
		checkFatal(e)
		checkFatal(a.db.Close())
		return
	}
	m, e := startManaged(a, user, "")
	checkFatal(e)
	addr := os.Getenv("INKNOTE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18738"
	}
	v4, e := net.Listen("tcp4", addr)
	checkFatal(e)
	handler := m.handlerManaged()
	server := func() *http.Server {
		return &http.Server{Handler: handler, ReadHeaderTimeout: 6 * time.Second, ReadTimeout: 25 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	}
	var v6 *http.Server
	m.ipv6 = func(on bool) error {
		if !on {
			if v6 != nil {
				v6.Close()
				v6 = nil
			}
			return nil
		}
		if v6 != nil {
			return nil
		}
		host, port, err := net.SplitHostPort(v4.Addr().String())
		if err != nil {
			return err
		}
		bind := "::"
		if strings.HasPrefix(host, "127.") {
			bind = "::1"
		}
		l, err := net.Listen("tcp6", net.JoinHostPort(bind, port))
		if err != nil {
			return err
		}
		v6 = server()
		go func(s *http.Server) {
			if e := s.Serve(l); e != http.ErrServerClosed {
				log.Print(e)
			}
		}(v6)
		return nil
	}
	if m.v6 {
		if err := m.ipv6(true); err != nil {
			log.Print("IPv6 不可用，恢复关闭状态")
			checkFatal(m.persistDefaults(m.defaults, false))
		}
	}
	go func() {
		for range time.Tick(30 * time.Second) {
			a.clean()
		}
	}()
	log.Print("墨签协作版已启动 ", v4.Addr())
	checkFatal(server().Serve(v4))
}
