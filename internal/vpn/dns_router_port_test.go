package vpn

import (
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

// FCR 3343: the port that the system chose for UDP was in use for TCP, and the start failed.
func TestDNSRouterChoosesAgainWhenTheTCPPortIsTaken(t *testing.T) {
	for _, tc := range []struct {
		name, listen string
		taken, tries int
		fails        bool
	}{
		{"the system chooses the port", "127.0.0.1:0", 2, 3, false},
		{"every choice is taken", "127.0.0.1:0", 100, 10, true},
		{"the caller chose the port", freeDNSAddress(t), 100, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tries := 0
			previous := listenTCP
			t.Cleanup(func() { listenTCP = previous })
			listenTCP = func(network string, address *net.TCPAddr) (*net.TCPListener, error) {
				tries++
				if tries <= tc.taken {
					return nil, errors.New("address already in use")
				}
				// Any free port will do here: the chosen one can be in use on a busy computer.
				return previous(network, &net.TCPAddr{IP: address.IP})
			}
			router, err := startDNSRouter(netip.MustParseAddrPort(tc.listen), nil, time.Second)
			if err == nil {
				t.Cleanup(router.Close)
			}
			if (err != nil) != tc.fails || tries != tc.tries {
				t.Errorf("err = %v after %d tries, want failure %v after %d", err, tries, tc.fails, tc.tries)
			}
		})
	}
}

// freeDNSAddress is a loopback address with a port that was free a moment ago.
func freeDNSAddress(t *testing.T) string {
	t.Helper()
	udp, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	return udp.LocalAddr().String()
}
