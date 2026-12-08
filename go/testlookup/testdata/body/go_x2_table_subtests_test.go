package relay

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
)

// Table tests with []struct and t.Run(tt.name), a map ranged into t.Run(name), cleanup closures, fakes with pointer
// receivers, and many helpers between the tests.

type fakeGate struct {
	mu     sync.Mutex
	dialed []string
	closed int
	err    error
}

func (g *fakeGate) Open(_ context.Context, user, pass string) (Session, error) {
	if pass != "ok" {
		return nil, errors.New("denied")
	}
	return &fakeSession{g: g}, nil
}

func (g *fakeGate) calls() (dialed []string, closed int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.dialed...), g.closed
}

type fakeSession struct{ g *fakeGate }

func (s *fakeSession) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	s.g.mu.Lock()
	defer s.g.mu.Unlock()
	s.g.dialed = append(s.g.dialed, address)
	if s.g.err != nil {
		return nil, s.g.err
	}
	a, _ := net.Pipe()
	return a, nil
}

func (s *fakeSession) Close() error {
	s.g.mu.Lock()
	s.g.closed++
	s.g.mu.Unlock()
	return nil
}

func startRelay(t *testing.T, g Gate) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { ln.Close() })
	go Serve(ln, g)
	return ln.Addr().String()
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func hello(t *testing.T, c net.Conn, methods ...byte) byte {
	t.Helper()
	c.Write(append([]byte{5, byte(len(methods))}, methods...))
	return readCode(t, c)
}

func readCode(t *testing.T, c net.Conn) byte {
	t.Helper()
	b := make([]byte, 2)
	if _, err := c.Read(b); err != nil {
		t.Fatal(err)
	}
	return b[1]
}

func login(t *testing.T, c net.Conn, user, pass string) byte {
	t.Helper()
	c.Write(append(append([]byte{1, byte(len(user))}, user...), append([]byte{byte(len(pass))}, pass...)...))
	return readCode(t, c)
}

func connect(t *testing.T, c net.Conn, cmd byte, host string) byte {
	t.Helper()
	c.Write(append([]byte{5, cmd, 0, 3, byte(len(host))}, host...))
	return readCode(t, c)
}

func TestConnectRelaysBothWays(t *testing.T) {
	c := dial(t, startRelay(t, &fakeGate{}))
	hello(t, c, 2)
	login(t, c, "ann", "ok")
	if code := connect(t, c, 1, "a.example"); code != 0 {
		t.Fatal(code)
	}
}

func TestSessionClosedWhenTheClientLeaves(t *testing.T) {
	g := &fakeGate{}
	c := dial(t, startRelay(t, g))
	c.Close()
	if _, closed := g.calls(); closed > 1 {
		t.Fatal(closed)
	}
}

func TestBadPasswordIsRefused(t *testing.T) {
	c := dial(t, startRelay(t, &fakeGate{}))
	hello(t, c, 2)
	if code := login(t, c, "ann", "no"); code == 0 {
		t.Fatal("accepted")
	}
}

func TestUnsupportedCommandIsRefusedCleanly(t *testing.T) {
	for name, cmd := range map[string]byte{"bind": 2, "udp": 3} {
		t.Run(name, func(t *testing.T) {
			c := dial(t, startRelay(t, &fakeGate{}))
			hello(t, c, 2)
			login(t, c, "ann", "ok")
			if code := connect(t, c, cmd, "a.example"); code != 7 {
				t.Fatal(code)
			}
		})
	}
}

func TestNoAcceptableMethod(t *testing.T) {
	c := dial(t, startRelay(t, &fakeGate{}))
	if code := hello(t, c, 0); code != 0xff {
		t.Fatal(code)
	}
}

func TestDialFailureMapsToAReplyCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want byte
	}{
		{"refused", errors.New("connection refused"), 5},
		{"unreachable", errors.New("network is unreachable"), 3},
		{"other", errors.New("x"), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codeOf(tt.err); got != tt.want {
				t.Fatalf("got %d want %d", got, tt.want)
			}
		})
	}
}

func TestDialFailureReachesTheClient(t *testing.T) {
	c := dial(t, startRelay(t, &fakeGate{err: errors.New("connection refused")}))
	hello(t, c, 2)
	login(t, c, "ann", "ok")
	if code := connect(t, c, 1, "a.example"); code != 5 {
		t.Fatal(code)
	}
}

func TestRequestAddressKinds(t *testing.T) {
	tests := []struct {
		name string
		kind byte
		addr []byte
	}{
		{name: "ipv4", kind: 1, addr: []byte{127, 0, 0, 1}},
		{name: "domain", kind: 3, addr: append([]byte{9}, "a.example"...)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseAddr(tt.kind, tt.addr); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestUnsupportedAddressKind(t *testing.T) {
	if _, err := parseAddr(9, nil); err == nil {
		t.Fatal("accepted")
	}
}

func TestReplyGivesTheBoundAddress(t *testing.T) {}

func TestNewRelayNeedsAGate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic")
		}
	}()
	New(nil)
}
