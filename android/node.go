package main

import (
	"context"
	"net/netip"
	"os"
	"sync"
	"time"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tsnet"
	"tailscale.com/types/logger"
)

type node interface {
	Up(context.Context) (*ipnstate.Status, error)
	Loopback() (addr, proxy, localAPI string, err error)
	Close() error
}

type snapshot map[string]any

// Kotlin serializes start/status/signOut. Only the worker runs concurrently.
type manager struct {
	server  node
	cancel  context.CancelFunc
	result  chan snapshot
	current snapshot
}

func (m *manager) start(s node) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	m.server, m.cancel = s, cancel
	m.current = snapshot{"state": "starting"}
	m.result = make(chan snapshot, 1)
	go func() {
		defer cancel()
		m.result <- connect(ctx, s)
	}()
}

func connect(ctx context.Context, s node) snapshot {
	status, err := s.Up(ctx)
	if err != nil {
		// Backend errors can contain credentials or login URLs.
		return snapshot{"state": "error", "error": "Tailnet could not connect. Check the network and device authorization."}
	}
	addr, password, _, err := s.Loopback()
	endpoint, parseErr := netip.ParseAddrPort(addr)
	if err != nil || parseErr != nil || !endpoint.Addr().IsLoopback() || endpoint.Port() == 0 || password == "" {
		return snapshot{"state": "error", "error": "Tailnet could not open its loopback proxy."}
	}
	var ip4, ip6 string
	for _, ip := range status.TailscaleIPs {
		if ip.Is4() {
			ip4 = ip.String()
		} else if ip.Is6() {
			ip6 = ip.String()
		}
	}
	return snapshot{"state": "running", "ip4": ip4, "ip6": ip6, "proxyHost": endpoint.Addr().String(), "proxyPort": endpoint.Port(), "proxyCredential": password}
}

func (m *manager) status() snapshot {
	select {
	case m.current = <-m.result:
		m.result = nil
		if m.current["state"] == "error" {
			m.close()
		}
	default:
	}
	return m.current
}

func (m *manager) close() {
	if m.server != nil {
		m.cancel()
		if m.result != nil {
			<-m.result
		}
		m.server.Close()
		m.server, m.cancel, m.result = nil, nil, nil
	}
}

func (m *manager) signOut(dir string) snapshot {
	m.close()
	m.current = snapshot{"state": "stopped"}
	if os.RemoveAll(dir) != nil {
		m.current = snapshot{"state": "error", "error": "Tailnet could not delete its device identity."}
	}
	return m.current
}

var app = manager{current: snapshot{"state": "stopped"}}
var calls sync.Mutex

func request(action, dir, host, key string) snapshot {
	calls.Lock()
	defer calls.Unlock()
	switch action {
	case "start":
		if app.server == nil {
			app.start(&tsnet.Server{Dir: dir, Hostname: host, AuthKey: key, UserLogf: logger.Discard, Logf: logger.Discard})
		}
	case "stop":
		return app.signOut(dir)
	case "status":
		return app.status()
	}
	return app.current
}

func main() {}
