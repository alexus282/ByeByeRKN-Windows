package engine

import (
	"context"
	"time"

	"github.com/alexus282/ByeByeRKN-Windows/catalog"
	"github.com/alexus282/ByeByeRKN-Windows/probe"
	"github.com/alexus282/ByeByeRKN-Windows/store"
	"github.com/alexus282/ByeByeRKN-Windows/warp"
)

const (
	quickTraceTimeout = 3 * time.Second
	switchLimit       = 4
)

func otherHosts(endpoints []string, previous string) []string {
	host := catalog.HostOf(previous)
	var out []string
	for _, endpoint := range endpoints {
		if catalog.HostOf(endpoint) != host {
			out = append(out, endpoint)
		}
	}
	return out
}

// Hits arrive sorted by RTT. Test the fastest address of each family first
// so a whole block that only answers handshakes cannot monopolize the search.
func orderedRoutes(hits []probe.Hit, previous string) []store.Candidate {
	seen := make(map[string]bool)
	hosts := make(map[string]bool)
	var first, rest []store.Candidate
	if previous != "" {
		seen[catalog.FamilyOf(previous)] = true
		hosts[catalog.HostOf(previous)] = true
	}
	for _, hit := range hits {
		if previous != "" {
			host := catalog.HostOf(hit.Endpoint)
			if hosts[host] {
				continue
			}
			hosts[host] = true
		}
		family := catalog.FamilyOf(hit.Endpoint)
		route := store.Candidate{Endpoint: hit.Endpoint, Params: hit.Params, RTTMs: hit.RTT.Milliseconds(), MTU: defaultMTU}
		if seen[family] {
			rest = append(rest, route)
		} else {
			first = append(first, route)
			seen[family] = true
		}
	}
	return append(first, rest...)
}

// During automatic selection, give the next address a chance before
// spending two more tunnel setups on smaller MTUs for the same address.
func (c *Controller) tryRoutes(ctx context.Context, account *warp.WarpAccount, settings store.Settings, routes []store.Candidate, switching bool) result {
	if len(routes) == 1 && !switching {
		return c.try(ctx, account, settings, routes[0])
	}
	reason := noHandshake
	type fallback struct {
		route store.Candidate
		steps []int
	}
	var retry []fallback
	for i, route := range routes {
		if ctx.Err() != nil || (switching && i >= switchLimit) {
			break
		}
		outcome := c.tryMTUs(ctx, account, settings, route, []int{defaultMTU}, true)
		switch outcome {
		case traceFailed:
			retry = append(retry, fallback{route, mtuSteps[1:]})
		case noHandshake:
			retry = append(retry, fallback{route, mtuSteps})
		case outsideWarp, serverRouteFailed, invalidEndpoint, endpointDNS:
		default:
			return outcome
		}
		reason = reason.prefer(outcome)
	}
	// A user-requested switch has a verified fallback. Normal startup still
	// gives slower routes a full trace timeout and the usual MTU ladder.
	if !switching {
		for _, next := range retry {
			if ctx.Err() != nil {
				break
			}
			outcome := c.tryMTUs(ctx, account, settings, next.route, next.steps, false)
			switch outcome {
			case traceFailed, noHandshake, outsideWarp, serverRouteFailed, invalidEndpoint, endpointDNS:
				reason = reason.prefer(outcome)
			default:
				return outcome
			}
		}
	}
	return reason
}
