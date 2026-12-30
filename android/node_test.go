package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tailscale.com/ipn/ipnstate"
)

type fakeNode struct {
	status   atomic.Pointer[ipnstate.Status]
	ready    chan struct{}
	wait     bool
	failure  error
	closed   bool
	endpoint string
}

func (f *fakeNode) Up(ctx context.Context) (*ipnstate.Status, error) {
	if f.wait {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.ready:
		}
	}
	return &ipnstate.Status{TailscaleIPs: []netip.Addr{netip.MustParseAddr("fd00::42"), netip.MustParseAddr("100.64.0.7")}}, f.failure
}
func (f *fakeNode) StatusWithoutPeers(context.Context) (*ipnstate.Status, error) {
	return f.status.Load(), nil
}
func (f *fakeNode) Loopback() (string, string, string, error) {
	return f.endpoint, "proxy-only", "private-local-api", nil
}
func (f *fakeNode) Close() error { f.closed = true; return nil }

func terminal(t *testing.T, m *manager) snapshot {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := m.status(); got["state"] != "starting" {
			return got
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("startup did not finish")
	return nil
}

func TestRunningAndSignOut(t *testing.T) {
	var m manager
	s := &fakeNode{endpoint: "127.0.0.1:34567"}
	m.start(s, false)
	want := snapshot{"state": "running", "ip4": "100.64.0.7", "ip6": "fd00::42", "proxyHost": "127.0.0.1", "proxyPort": uint16(34567), "proxyCredential": "proxy-only"}
	if got := terminal(t, &m); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "identity"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	m.signOut(dir)
	if _, err := os.Stat(dir); !os.IsNotExist(err) || !s.closed || !reflect.DeepEqual(m.status(), snapshot{"state": "stopped"}) {
		t.Fatal("identity or session survived sign-out")
	}
}

func TestForegroundChecksBackendAndSOCKSBeforeRestoringProxy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var greeting [3]byte
		if _, err := io.ReadFull(c, greeting[:]); err == nil && greeting == [3]byte{5, 1, 2} {
			c.Write([]byte{5, 2})
		}
	}()
	s := &fakeNode{endpoint: ln.Addr().String()}
	var m manager
	m.start(s, true)
	defer m.close()
	terminal(t, &m)
	st := &ipnstate.Status{BackendState: "Running", TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.9")}}
	s.status.Store(st)
	m.recover("check")
	if !reflect.DeepEqual(m.current, snapshot{"state": "starting"}) {
		t.Fatal("stale proxy during probe")
	}
	if got := terminal(t, &m); got["ip4"] != "100.64.0.9" || s.closed {
		t.Fatal("healthy listener replaced or stale addresses retained")
	}
	ln.Close()
	if healthy(s) != nil {
		t.Fatal("closed listener accepted")
	}
	s.status.Store(&ipnstate.Status{BackendState: "Stopped", TailscaleIPs: st.TailscaleIPs})
	m.recover("check")
	m.recover("restart")
	m.signOut(t.TempDir())
	m.recover("restart")
	if !s.closed || m.status()["state"] != "stopped" {
		t.Fatal("recovery survived sign-out")
	}
}

func TestCancelDuringStartupThenRestart(t *testing.T) {
	var m manager
	s := &fakeNode{wait: true}
	m.start(s, true)
	if m.status()["state"] != "starting" {
		t.Fatal("expected pending startup")
	}
	m.signOut(t.TempDir())
	if !s.closed || m.status()["state"] != "stopped" {
		t.Fatal("late result replaced stopped state")
	}
	m.start(&fakeNode{endpoint: "127.0.0.1:1234"}, true)
	if got := terminal(t, &m); got["state"] != "running" {
		t.Fatal(got)
	}
	m.close()
}

func TestFailureClosesNodeAndRedactsSecrets(t *testing.T) {
	for _, s := range []*fakeNode{{failure: errors.New("secret")}, {endpoint: "0.0.0.0:9999"}} {
		var m manager
		m.start(s, false)
		got := terminal(t, &m)
		if !s.closed || got["state"] != "error" || len(got) != 2 || got["error"] == "secret" {
			t.Fatal(got)
		}
	}
}

func TestInteractiveProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var m manager
		s := &fakeNode{wait: true, ready: make(chan struct{}), endpoint: "127.0.0.1:1234"}
		m.start(s, true)
		defer m.close()
		check := func(state, url string, elapsed time.Duration, want snapshot) {
			t.Helper()
			s.status.Store(&ipnstate.Status{BackendState: state, AuthURL: url})
			time.Sleep(elapsed)
			synctest.Wait()
			if got := m.status(); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: got %v, want %v", state, got, want)
			}
		}
		check("NeedsLogin", "", 2*time.Second, snapshot{"state": "starting"})
		const first = "https://login.tailscale.com/a/mock_1"
		const second = "https://login.tailscale.com/a/mock-2"
		check("NeedsLogin", first, 5*time.Minute, snapshot{"state": "needs_login", "authUrl": first})
		check("NeedsLogin", second, time.Second, snapshot{"state": "needs_login", "authUrl": second})
		for _, invalid := range []string{first + "?q", first + "#x", "https://login.tailscale.com@other.invalid/a/x", "https://login.tailscale.com:443/a/test", "http://login.tailscale.com/a/test"} {
			check("NeedsLogin", invalid, time.Second, snapshot{"state": "starting"})
		}
		check("NeedsLogin", "", time.Second, snapshot{"state": "starting"})
		check("NeedsMachineAuth", second, 10*time.Minute, snapshot{"state": "needs_machine_auth"})
		close(s.ready)
		synctest.Wait()
		if got := m.status(); got["state"] != "running" || got["authUrl"] != nil {
			t.Fatal(got)
		}
	})
}

func TestSignOutDuringLoginAndKeyRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var m manager
		st := &ipnstate.Status{BackendState: "NeedsLogin", AuthURL: "https://login.tailscale.com/a/mock"}
		s := &fakeNode{wait: true}
		s.status.Store(st)
		m.start(s, true)
		time.Sleep(2 * time.Second)
		m.recover("check")
		m.recover("restart")
		if m.status()["state"] != "needs_login" {
			t.Fatal("expected login")
		}
		m.signOut(t.TempDir())
		if !reflect.DeepEqual(m.status(), snapshot{"state": "stopped"}) {
			t.Fatal("login survived sign-out")
		}
		retry := &fakeNode{wait: true}
		retry.status.Store(st)
		m.start(retry, false)
		time.Sleep(5 * time.Second)
		if !reflect.DeepEqual(m.status(), snapshot{"state": "starting"}) {
			t.Fatal("key join offered interactive login")
		}
		time.Sleep(90 * time.Second)
		if got := m.status(); got["state"] != "error" || got["authUrl"] != nil {
			t.Fatal(got)
		}
	})
}
