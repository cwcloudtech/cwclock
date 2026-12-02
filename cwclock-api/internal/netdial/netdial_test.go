package netdial

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"
	"time"
)

func TestIPv4Fallback(t *testing.T) {
	dns := &net.DNSError{Err: "server misbehaving", Name: "api.test"}
	run := func(ctx context.Context, network string, fails map[string]error, hang bool) ([]string, net.Conn, error) {
		calls := []string{}
		c, err := withIPv4Fallback(func(ctx context.Context, network, _ string) (net.Conn, error) {
			calls = append(calls, network)
			if hang && network == "tcp" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			if e := fails[network]; e != nil {
				return nil, e
			}
			a, _ := net.Pipe()
			return a, nil
		}, 20*time.Millisecond)(ctx, network, "api.test:443")
		return calls, c, err
	}
	both := []string{"tcp", "tcp4"}
	bg := context.Background()
	if calls, c, err := run(bg, "tcp", nil, false); err != nil || c == nil || !reflect.DeepEqual(calls, []string{"tcp"}) {
		t.Errorf("success: %v %v", calls, err)
	}
	if calls, c, err := run(bg, "tcp", map[string]error{"tcp": dns}, false); err != nil || c == nil || !reflect.DeepEqual(calls, both) {
		t.Errorf("dns failure: %v %v", calls, err)
	}
	if calls, c, err := run(bg, "tcp", nil, true); err != nil || c == nil || !reflect.DeepEqual(calls, both) {
		t.Errorf("hang: %v %v", calls, err)
	}
	if calls, _, err := run(bg, "tcp", map[string]error{"tcp": dns, "tcp4": errors.New("other")}, false); !errors.Is(err, dns) || !reflect.DeepEqual(calls, both) {
		t.Errorf("both fail: %v %v", calls, err)
	}
	done, cancel := context.WithCancel(bg)
	cancel()
	if calls, _, err := run(done, "tcp", map[string]error{"tcp": dns}, false); err == nil || len(calls) != 1 {
		t.Errorf("cancelled: %v %v", calls, err)
	}
}
