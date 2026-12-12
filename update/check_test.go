package update

import (
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

type github struct {
	calls    int
	location string
}

func (g *github) RoundTrip(req *http.Request) (*http.Response, error) {
	g.calls++
	if req.URL.String() != Latest || g.location == "" {
		return nil, errors.New("offline")
	}
	return &http.Response{StatusCode: 302, Header: http.Header{"Location": {g.location}}, Body: http.NoBody, Request: req}, nil
}

func TestReleaseRedirect(t *testing.T) {
	for _, target := range []string{
		"https://example.org/releases/tag/v1.0.0",
		"https://github.com/alexus282/ByeByeRKN/releases/tag/v1.0.0",
		releases + "tag/v2.0.0-rc1", releases + "tag/v2.0", releases + "tag/v2.0.0?next=123",
	} {
		g := &github{location: target}
		if v, err := fetch(g); v != "" || err == nil || g.calls != 1 {
			t.Fatalf("unexpected handling of %q: %q, %v, %d", target, v, err, g.calls)
		}
	}
}

func TestCheckCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user", "updates.json")
	now := time.Now()
	g := &github{location: releases + "tag/v0.10.0"}
	checkAt := func(installed string, manual bool, age time.Duration, want string, calls int, offline bool) {
		t.Helper()
		got, err := check(installed, manual, path, now.Add(age), g)
		if got != want || g.calls != calls || (err != nil) != offline {
			t.Fatalf("version=%q, requests=%d, error=%v", got, g.calls, err)
		}
	}
	checkAt("0.2.0", false, 0, "0.10.0", 1, false)
	checkAt("0.10.0", false, time.Hour, "", 1, false)
	checkAt("1.0.0", false, time.Hour, "", 1, false)
	g.location = ""
	checkAt("0.2.0", true, time.Hour, "0.10.0", 2, true)
	checkAt("0.2.0", false, 24*time.Hour, "0.10.0", 3, true)
	g.location = "/alexus282/ByeByeRKN-Windows/releases/tag/v1.0.0"
	checkAt("0.2.0", false, 25*time.Hour, "1.0.0", 4, false)
}
