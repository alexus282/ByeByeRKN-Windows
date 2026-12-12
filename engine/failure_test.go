package engine

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alexus282/ByeByeRKN-Windows/store"
	"github.com/alexus282/ByeByeRKN-Windows/wintunnel"
)

type failingRunner struct {
	*recordingRunner
	match string
}

func (r failingRunner) Run(name string, args ...string) error {
	if strings.Contains(strings.Join(args, " "), r.match) {
		return errors.New("netsh detail")
	}
	return r.recordingRunner.Run(name, args...)
}

func TestConnectionFailureStages(t *testing.T) {
	for _, tc := range []struct {
		want    result
		openErr error
		command string
	}{
		{noAccess, os.ErrPermission, ""},
		{missingDLL, syscall.ERROR_MOD_NOT_FOUND, ""},
		{openFailed, errors.New("adapter detail"), ""},
		{configureFailed, nil, "set interface"},
		{dnsFailed, nil, "set dnsservers"},
		{serverRouteFailed, nil, "add route 162.159."},
		{defaultRouteFailed, nil, "add route 0.0.0.0/1"},
		{traceFailed, nil, ""},
		{outsideWarp, nil, ""},
	} {
		t.Run(string(tc.want), func(t *testing.T) {
			c, core, runner := newTestController(t)
			core.openErr = tc.openErr
			if tc.command != "" {
				c.net = wintunnel.New(failingRunner{runner, tc.command})
			}
			core.stats = Stats{Handshake: time.Now()}
			c.trace = func(context.Context) (Exit, error) {
				// All subsequent MTU retries time out. Keep the first verified cause.
				core.stats = Stats{}
				if tc.want == outsideWarp {
					return Exit{Warp: false}, nil
				}
				return Exit{}, context.DeadlineExceeded
			}
			got := c.try(context.Background(), testAccount(), store.Settings{}, store.Candidate{Endpoint: "162.159.192.1:2408"})
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			for _, session := range core.sessions {
				if !session.closed {
					t.Fatal("failed session still open")
				}
			}
		})
	}
}

func TestInvalidManualAddressKeepsAccount(t *testing.T) {
	c, core, _ := newTestController(t)
	if err := c.store.SetAccount(testAccount()); err != nil {
		t.Fatal(err)
	}
	if err := c.store.SetSettings(store.Settings{ManualEndpoint: "127.0.0.1:65536"}); err != nil {
		t.Fatal(err)
	}
	if err := c.connectOnce(context.Background(), true, ""); err == nil || err.Error() != string(invalidEndpoint) {
		t.Fatalf("got %v", err)
	}
	if c.store.Account() == nil || len(core.uapi) != 0 {
		t.Fatal("bad address changed the account or opened the adapter")
	}
}

type registrationTransport struct {
	code int
	err  error
}

func (r registrationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if r.err != nil {
		return nil, r.err
	}
	return &http.Response{StatusCode: r.code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("raw API detail"))}, nil
}

func TestRegistrationFailureStatus(t *testing.T) {
	for _, tc := range []struct {
		transport registrationTransport
		want      string
	}{
		{registrationTransport{code: 429}, "Слишком много регистраций"},
		{registrationTransport{code: 503}, "временно недоступен"},
		{registrationTransport{code: 403}, "отклонил регистрацию"},
		{registrationTransport{err: &net.DNSError{Name: "invalid.test", Err: "raw DNS detail"}}, "DNS"},
		{registrationTransport{err: context.DeadlineExceeded}, "не ответил вовремя"},
		{registrationTransport{err: errors.New("raw network detail")}, "Нет связи с сервисом регистрации"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			c, _, _ := newTestController(t)
			client := &http.Client{Transport: tc.transport}
			c.api.Client, c.api.Split = client, client
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			var message string
			c.OnStatus = func(s Status) {
				if s.State == Failed {
					message = s.Text
					cancel()
				}
			}
			c.loop(ctx)
			if !strings.Contains(message, tc.want) || strings.Contains(message, "raw") {
				t.Fatalf("status: %q", message)
			}
		})
	}
}
