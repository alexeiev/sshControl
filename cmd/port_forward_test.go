package cmd

import (
	"net"
	"testing"
)

func TestPortForwardLocalEndpoint(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, bind, network, address string
	}{
		{name: "padrão", network: "tcp4", address: "127.0.0.1:8080"},
		{name: "IPv4 explícito", bind: "192.168.1.10", network: "tcp4", address: "192.168.1.10:8080"},
		{name: "IPv4 curinga explícito", bind: "0.0.0.0", network: "tcp4", address: "0.0.0.0:8080"},
		{name: "IPv6 explícito", bind: "::1", network: "tcp6", address: "[::1]:8080"},
		{name: "endereço inválido", bind: "host.local"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			network, address, err := (PortForward{LocalBind: tt.bind, LocalPort: 8080}).localEndpoint()
			if (err != nil) != (tt.address == "") || network != tt.network || address != tt.address {
				t.Fatalf("endpoint de escuta = (%q, %q, %v), esperado (%q, %q)", network, address, err, tt.network, tt.address)
			}
		})
	}
}

func TestPortForwardDefaultListenerBindsLoopback(t *testing.T) {
	t.Parallel()

	network, address, err := (PortForward{}).localEndpoint()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen(network, address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	if ip := listener.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
		t.Fatalf("listener de port forward fora do loopback: %s", ip)
	}
}
