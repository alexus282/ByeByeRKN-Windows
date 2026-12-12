package engine

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/alexus282/ByeByeRKN-Windows/awg"
	"github.com/alexus282/ByeByeRKN-Windows/probe"
	"github.com/alexus282/ByeByeRKN-Windows/store"
)

func hit(endpoint string) probe.Hit {
	return probe.Hit{Route: probe.Route{Endpoint: endpoint, Params: awg.NewParams(awg.QUIC, "")}}
}

func TestQuickPassBeforeMTURetries(t *testing.T) {
	c, core, _ := newTestController(t)
	core.stats = Stats{Handshake: time.Now(), Rx: probe.ResponseSize, Tx: 27332}
	routes := orderedRoutes([]probe.Hit{hit("192.0.2.1:2408"), hit("192.0.2.2:2408"), hit("203.0.113.1:2408"), hit("198.51.100.1:2408"), hit("198.51.100.2:2408")}, "")
	if routes[1].Endpoint != "203.0.113.1:2408" {
		t.Fatal("did not prioritize distinct families")
	}
	calls := 0
	c.trace = func(ctx context.Context) (Exit, error) {
		calls++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 3*time.Second {
			t.Fatal("expected a short trace deadline")
		}
		if calls < 5 {
			return Exit{}, context.DeadlineExceeded
		}
		return Exit{Warp: true, Colo: "DME", Country: "RU"}, nil
	}
	if got := c.tryRoutes(context.Background(), testAccount(), store.Settings{}, routes, false); got != connected {
		t.Fatal(got)
	}
	if !slices.Equal(core.mtus, []int{1280, 1280, 1280, 1280, 1280}) || c.diagnosed {
		t.Fatalf("unnecessary work: %v, diagnostics %v", core.mtus, c.diagnosed)
	}
	if c.Current().Endpoint != routes[4].Endpoint || c.store.LastGood().Endpoint != routes[4].Endpoint {
		t.Fatal("unverified route remembered")
	}
	c.closeTunnel()
}

func TestQuickPassStillRetriesMTU(t *testing.T) {
	c, core, _ := newTestController(t)
	core.stats = Stats{Handshake: time.Now()}
	c.trace = func(ctx context.Context) (Exit, error) {
		if len(core.mtus) < 3 {
			return Exit{}, context.DeadlineExceeded
		}
		if _, ok := ctx.Deadline(); ok {
			t.Fatal("quick timeout leaked to fallback")
		}
		return Exit{Warp: true, Colo: "FRA"}, nil
	}
	routes := orderedRoutes([]probe.Hit{hit("192.0.2.1:2408"), hit("203.0.113.1:2408")}, "")
	if got := c.tryRoutes(context.Background(), testAccount(), store.Settings{}, routes, false); got != connected {
		t.Fatal(got)
	}
	if !slices.Equal(core.mtus, []int{1280, 1280, 1200}) {
		t.Fatal(core.mtus)
	}
	c.closeTunnel()
}

func TestNextNodeAndFallback(t *testing.T) {
	const first = "192.0.2.1:2408"
	const second = "203.0.113.1:2408"
	candidates := otherHosts([]string{first, "192.0.2.1:443", second}, first)
	if !slices.Equal(candidates, []string{second}) {
		t.Fatal(candidates)
	}
	alternatives := orderedRoutes([]probe.Hit{hit(first), hit("192.0.2.1:443"), hit("192.0.2.2:443"), hit(second), hit("203.0.113.1:500")}, first)
	if len(alternatives) != 2 || alternatives[0].Endpoint != second {
		t.Fatalf("switch order: %+v", alternatives)
	}
	for _, test := range []struct {
		name, want string
		success    bool
	}{{"replace", second, true}, {"restore", first, false}} {
		t.Run(test.name, func(t *testing.T) {
			c, core, _ := newTestController(t)
			core.stats = Stats{Handshake: time.Now()}
			if err := c.store.SetAccount(testAccount()); err != nil {
				t.Fatal(err)
			}
			attempts := 0
			c.scan = func(_ *probe.Scanner, _ []string, _ []awg.Params, _ func(int, int, int)) []probe.Hit {
				attempts++
				if attempts == 1 {
					return []probe.Hit{hit(first)}
				}
				return []probe.Hit{hit(second)}
			}
			c.trace = func(ctx context.Context) (Exit, error) {
				if len(core.mtus) == 2 && !test.success {
					return Exit{}, context.DeadlineExceeded
				}
				return Exit{Warp: true, Colo: "DME", Country: "RU"}, nil
			}
			ready := make(chan string, 4)
			c.OnStatus = func(s Status) {
				if s.State == Connected {
					ready <- s.Endpoint
				}
			}
			waitFor := func(want string) {
				t.Helper()
				select {
				case got := <-ready:
					if got != want {
						t.Fatalf("got %s, want %s", got, want)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("no connected status")
				}
			}
			c.Connect()
			defer c.Disconnect()
			waitFor(first)
			if err := c.NextNode(); err != nil {
				t.Fatal(err)
			}
			waitFor(test.want)
			c.Disconnect()
			if attempts != 2 || c.store.LastGood().Endpoint != test.want || c.store.Account() == nil {
				t.Fatal("incorrect state after switch")
			}
			if c.Running() || c.NextNode() == nil {
				t.Fatal("idle engine accepted switch")
			}
			for _, session := range core.sessions {
				if !session.closed {
					t.Fatal("session left open")
				}
			}
		})
	}
}

func TestNextNodeCancellation(t *testing.T) {
	c, core, _ := newTestController(t)
	core.stats = Stats{Handshake: time.Now()}
	if err := c.store.SetAccount(testAccount()); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	c.scan = func(_ *probe.Scanner, _ []string, _ []awg.Params, _ func(int, int, int)) []probe.Hit {
		attempts++
		if attempts == 1 {
			return []probe.Hit{hit("192.0.2.1:2408")}
		}
		return []probe.Hit{hit("203.0.113.1:2408")}
	}
	started := make(chan struct{})
	c.trace = func(ctx context.Context) (Exit, error) {
		if attempts == 1 {
			return Exit{Warp: true, Colo: "DME"}, nil
		}
		close(started)
		<-ctx.Done()
		return Exit{}, ctx.Err()
	}
	c.OnStatus = func(s Status) {
		if s.State == Connected {
			if err := c.NextNode(); err != nil {
				t.Error(err)
			}
		}
	}
	c.Connect()
	defer c.Disconnect()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("switch never started")
	}
	c.Disconnect()
	if c.Running() || len(core.mtus) != 2 || c.store.LastGood().Endpoint != "192.0.2.1:2408" {
		t.Fatal("cancel reconnected or lost last good route")
	}
}
