package main

import (
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tsnet"
	"tailscale.com/types/logger"
)

type node interface {
	Up(context.Context) (*ipnstate.Status, error)
	StatusWithoutPeers(context.Context) (*ipnstate.Status, error)
	Loopback() (addr, proxy, localAPI string, err error)
	Close() error
}

type server struct{ *tsnet.Server }

func (s server) StatusWithoutPeers(ctx context.Context) (*ipnstate.Status, error) {
	// tsnet.LocalClient uses the node's in-memory listener, not Loopback.
	client, err := s.LocalClient()
	if err != nil {
		return nil, err
	}
	return client.StatusWithoutPeers(ctx)
}

type snapshot map[string]any

var loginURL = regexp.MustCompile(`^https://login\.tailscale\.com/a/[A-Za-z0-9_-]+$`)

// Kotlin serializes start/status/signOut. The monitor publishes immutable snapshots.
type manager struct {
	dir, host string
	recovery  string
	server    node
	cancel    context.CancelFunc
	result    chan snapshot
	current   snapshot
	progress  atomic.Value
}

func (m *manager) start(s node, interactive bool) {
	ctx, cancel := context.WithCancel(context.Background())
	m.server, m.cancel = s, cancel
	m.current = snapshot{"state": "starting"}
	m.progress.Store(m.current)
	m.result = make(chan snapshot, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.monitor(ctx, s, interactive)
		cancel()
	}()
	go func() {
		result := connect(ctx, s)
		cancel()
		<-done
		m.result <- result
	}()
}

func (m *manager) monitor(ctx context.Context, s node, interactive bool) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	// Bound stalled connections, but don't charge time spent waiting for a person.
	stall := time.NewTimer(90 * time.Second)
	defer stall.Stop()
	waiting := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-stall.C:
			return
		case <-tick.C:
			poll, cancel := context.WithTimeout(ctx, 3*time.Second)
			st, err := s.StatusWithoutPeers(poll)
			cancel()
			next := snapshot{"state": "starting"}
			if err == nil && st != nil {
				switch st.BackendState {
				case ipn.NeedsMachineAuth.String():
					next = snapshot{"state": "needs_machine_auth"}
				case ipn.NeedsLogin.String():
					if interactive && loginURL.MatchString(st.AuthURL) {
						next = snapshot{"state": "needs_login", "authUrl": st.AuthURL}
					}
				}
			}
			if pending := next["state"] != "starting"; pending != waiting {
				waiting = pending
				if waiting {
					stall.Stop()
				} else {
					stall.Reset(90 * time.Second)
				}
			}
			m.progress.Store(next)
		}
	}
}

func connect(ctx context.Context, s node) snapshot {
	status, err := s.Up(ctx)
	if err != nil {
		// Backend errors can contain credentials or login URLs.
		return snapshot{"state": "error", "error": "Tailnet could not connect. Check the network and device authorization."}
	}
	return running(s, status, false)
}

func running(s node, status *ipnstate.Status, probe bool) snapshot {
	addr, password, _, err := s.Loopback()
	endpoint, parseErr := netip.ParseAddrPort(addr)
	if err != nil || parseErr != nil || !endpoint.Addr().IsLoopback() || endpoint.Port() == 0 || password == "" ||
		(probe && !socksReady(addr)) {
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

// Probe only the app's listener, never an arbitrary peer or the loopback LocalAPI.
func healthy(s node) snapshot {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	st, err := s.StatusWithoutPeers(ctx)
	if err != nil || st == nil || st.BackendState != ipn.Running.String() || len(st.TailscaleIPs) == 0 {
		return nil
	}
	next := running(s, st, true)
	if next["state"] != "running" {
		return nil
	}
	return next
}

func socksReady(addr string) bool {
	deadline := time.Now().Add(2 * time.Second)
	c, err := (&net.Dialer{Deadline: deadline}).Dial("tcp", addr)
	if err != nil {
		return false
	}
	defer c.Close()
	if err := c.SetDeadline(deadline); err != nil {
		return false
	}
	if _, err := c.Write([]byte{5, 1, 2}); err != nil {
		return false
	}
	var reply [2]byte
	_, err = io.ReadFull(c, reply[:])
	return err == nil && reply == [2]byte{5, 2}
}

func (m *manager) join(key string) {
	m.start(server{&tsnet.Server{Dir: m.dir, Hostname: m.host, AuthKey: key, UserLogf: logger.Discard, Logf: logger.Discard}}, key == "")
}

func (m *manager) recover(action string) {
	if m.recovery == "check" && action == "restart" {
		m.recovery = action // discard the pending probe, even if healthy
		return
	}
	if m.current["state"] != "running" && !(action == "restart" && m.current["state"] == "error" && m.dir != "") {
		return
	}
	m.current = snapshot{"state": "starting"}
	m.progress.Store(m.current)
	m.result = make(chan snapshot, 1)
	m.recovery = action
	if action == "restart" {
		m.result <- nil
	} else {
		go func() { m.result <- healthy(m.server) }()
	}
}

func (m *manager) status() snapshot {
	select {
	case result := <-m.result:
		m.result = nil
		m.progress.Store(snapshot(nil))
		if result == nil || m.recovery == "restart" {
			m.close()
			m.join("")
			return m.current
		}
		m.recovery = ""
		m.current = result
		if m.current["state"] == "error" {
			m.close()
		}
	default:
		if m.result != nil {
			return m.progress.Load().(snapshot)
		}
	}
	return m.current
}

func (m *manager) close() {
	m.recovery = ""
	if m.server != nil {
		m.cancel()
		if m.result != nil {
			<-m.result
			m.progress.Store(snapshot(nil))
		}
		m.server.Close()
		m.server, m.cancel = nil, nil
	}
	m.result = nil
}

func (m *manager) signOut(dir string) snapshot {
	m.close()
	m.dir, m.host = "", ""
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
		if app.server == nil && app.result == nil {
			app.dir, app.host = dir, host
			app.join(key)
		}
	case "check", "restart":
		app.recover(action)
	case "stop":
		return app.signOut(dir)
	case "status":
		return app.status()
	}
	return app.current
}

func main() {}
