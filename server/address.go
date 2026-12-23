package main

import (
	"crypto/rand"
	"math/big"
	"regexp"
)

var quickSlug = regexp.MustCompile("^[a-z]{4,5}$")

const retention = 7 * 24 * 60 * 60

// Older quick notes were all stored as text. Treat those as automatic,
// reserving an explicit value for a user's plain-text override.
func quickFormat(stored string) string {
	switch stored {
	case "text":
		return "auto"
	case "quick:text":
		return "text"
	default:
		return stored
	}
}

func letters(i, width int) string {
	b := make([]byte, width)
	for j := width - 1; j >= 0; j-- {
		b[j] = byte('a' + i%26)
		i /= 26
	}
	return string(b)
}

// Usually one indexed lookup is enough. On a crowded namespace walk every
// remaining option before considering a longer address. Caller holds a.mu.
func (a *app) available(width int, now int64) (string, error) {
	count := 1
	for i := 0; i < width; i++ {
		count *= 26
	}
	for tries := 0; tries < 12; tries++ {
		r, err := rand.Int(rand.Reader, big.NewInt(int64(count)))
		if err != nil {
			return "", err
		}
		slug := letters(int(r.Int64()), width)
		var exists bool
		err = a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM notes WHERE slug=? AND (expires=0 OR expires>?))", slug, now).Scan(&exists)
		if err != nil {
			return "", err
		}
		if !exists && slug != "admin" && slug != "login" {
			return slug, nil
		}
	}
	// Choose a random unused rank, then skip existing addresses in sorted order.
	const filter = "length(slug)=? AND slug NOT GLOB '*[^a-z]*' AND (expires=0 OR expires>?)"
	var used int
	if err := a.db.QueryRow("SELECT count(*) FROM notes WHERE "+filter, width, now).Scan(&used); err != nil {
		return "", err
	}
	if used >= count {
		return "", nil
	}
	query := "SELECT slug FROM notes WHERE " + filter
	args := []any{width, now}
	if width == 5 {
		// These routes are reserved and never assigned to a note.
		query += " UNION ALL SELECT 'admin' UNION ALL SELECT 'login'"
		used += 2
		if used >= count {
			return "", nil
		}
	}
	r, err := rand.Int(rand.Reader, big.NewInt(int64(count-used)))
	if err != nil {
		return "", err
	}
	rank := int(r.Int64())
	rows, err := a.db.Query(query+" ORDER BY slug", args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return "", err
		}
		idx := 0
		for i := 0; i < len(slug); i++ {
			idx = idx*26 + int(slug[i]-'a')
		}
		if idx > rank {
			break
		}
		rank++
	}
	return letters(rank, width), rows.Err()
}
