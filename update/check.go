// Package update checks the public Windows release page. It never downloads
// executables, follows a redirect or accepts a browser URL from the network.
package update

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	releases = "https://github.com/alexus282/ByeByeRKN-Windows/releases/"
	Latest   = releases + "latest"
	interval = 24 * time.Hour
)

var stable = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func newer(candidate, installed string) bool {
	parse := func(v string) []int {
		var numbers []int
		for _, part := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(part)
			numbers = append(numbers, n)
		}
		return numbers
	}
	return stable.MatchString(candidate) && stable.MatchString(installed) &&
		slices.Compare(parse(candidate), parse(installed)) > 0
}

// Like the Android app, read the first redirect instead of using the REST API,
// whose unauthenticated quota is shared by clients on the same exit IP.
func fetch(transport http.RoundTripper) (string, error) {
	client := http.Client{Timeout: 15 * time.Second, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(Latest)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		if location, err := resp.Location(); err == nil {
			tag, ok := strings.CutPrefix(location.String(), releases+"tag/")
			version := strings.TrimPrefix(tag, "v")
			if ok && stable.MatchString(version) {
				return version, nil
			}
		}
	}
	return "", errors.New("unexpected release redirect")
}

type result struct {
	Version string
	Checked time.Time
}

// Check returns a newer version or the empty string. A failed refresh can still
// return a previously known update, with the error for manual checks.
func Check(installed string, manual bool) (string, error) {
	var path string
	if dir, err := os.UserConfigDir(); err == nil {
		path = filepath.Join(dir, "ByeByeRKN", "updates.json")
	}
	return check(installed, manual, path, time.Now(), nil)
}

func check(installed string, manual bool, path string, now time.Time, transport http.RoundTripper) (string, error) {
	var last result
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &last) != nil || !stable.MatchString(last.Version) {
			last = result{}
		}
	}
	var checkErr error
	if age := now.Sub(last.Checked); manual || age < 0 || age >= interval {
		version, err := fetch(transport)
		checkErr = err
		if err == nil {
			last = result{Version: version, Checked: now}
			// Cache failures must not hide an available release.
			if path != "" && os.MkdirAll(filepath.Dir(path), 0700) == nil {
				data, _ := json.Marshal(last)
				os.WriteFile(path, data, 0600)
			}
		}
	}
	if newer(last.Version, installed) {
		return last.Version, checkErr
	}
	return "", checkErr
}
