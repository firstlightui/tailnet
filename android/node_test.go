package main

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tailscale.com/ipn/ipnstate"
)

type fakeNode struct {
	wait     bool
	failure  error
	closed   bool
	endpoint string
}

func (f *fakeNode) Up(ctx context.Context) (*ipnstate.Status, error) {
	if f.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &ipnstate.Status{TailscaleIPs: []netip.Addr{netip.MustParseAddr("fd00::42"), netip.MustParseAddr("100.64.0.7")}}, f.failure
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
	m.start(s)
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

func TestCancelDuringStartupThenRestart(t *testing.T) {
	var m manager
	s := &fakeNode{wait: true}
	m.start(s)
	if m.status()["state"] != "starting" {
		t.Fatal("expected pending startup")
	}
	m.signOut(t.TempDir())
	if !s.closed || m.status()["state"] != "stopped" {
		t.Fatal("late result replaced stopped state")
	}
	m.start(&fakeNode{endpoint: "127.0.0.1:1234"})
	if got := terminal(t, &m); got["state"] != "running" {
		t.Fatal(got)
	}
	m.close()
}

func TestFailureClosesNodeAndRedactsSecrets(t *testing.T) {
	for _, s := range []*fakeNode{{failure: errors.New("secret")}, {endpoint: "0.0.0.0:9999"}} {
		var m manager
		m.start(s)
		got := terminal(t, &m)
		if !s.closed || got["state"] != "error" || len(got) != 2 || got["error"] == "secret" {
			t.Fatal(got)
		}
	}
}
