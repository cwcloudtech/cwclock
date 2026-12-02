// Package netdial makes the outgoing HTTP calls (CWCloud emails, AI providers,
// OIDC, Discord...) fall back to IPv4 only.
package netdial

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// firstTry bounds the first attempt, so that the fallback still fits in the
// callers' own timeouts (10 to 15 seconds for most).
const firstTry = 5 * time.Second

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// withIPv4Fallback dials again in IPv4 only (A records only) when the
// connection can't be opened: a resolver failing on the AAAA lookup or a host
// without IPv6 routing. Nothing was sent yet, so no call is ever made twice.
func withIPv4Fallback(dial dialFunc, timeout time.Duration) dialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" {
			return dial(ctx, network, addr)
		}
		first, cancel := context.WithTimeout(ctx, timeout)
		conn, err := dial(first, network, addr)
		cancel()
		if err == nil || ctx.Err() != nil {
			return conn, err
		}
		conn4, err4 := dial(ctx, "tcp4", addr)
		if err4 != nil {
			return nil, err // the original cause says more
		}
		slog.WarnContext(ctx, "connected in IPv4 after a first failure", "addr", addr, "error", err)
		return conn4, nil
	}
}

// Install sets the fallback on the default transport (its proxy, pool and TLS
// settings are kept).
func Install() {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return
	}
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	t.DialContext = withIPv4Fallback(d.DialContext, firstTry)
}
