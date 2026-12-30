package rtmpserver

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tcpAddr(ip string) net.Addr {
	return &net.TCPAddr{IP: net.ParseIP(ip), Port: 40000}
}

func TestEmptyAllowlistAllowsEveryAddress(t *testing.T) {
	allowlist, err := ParseAllowlist("")
	require.NoError(t, err)

	assert.True(t, allowlist.Empty())
	assert.True(t, allowlist.Allows(tcpAddr("203.0.113.9")))

	var none *Allowlist
	assert.True(t, none.Allows(tcpAddr("203.0.113.9")))
}

func TestAllowlistOfAddressesAndNetworks(t *testing.T) {
	allowlist, err := ParseAllowlist("192.168.101.7, 192.168.103.0/24 172.17.0.1,fd00::/8")
	require.NoError(t, err)

	assert.True(t, allowlist.Allows(tcpAddr("192.168.101.7")))
	assert.True(t, allowlist.Allows(tcpAddr("192.168.103.168")))
	assert.True(t, allowlist.Allows(tcpAddr("172.17.0.1")))
	assert.True(t, allowlist.Allows(tcpAddr("fd00::12")))

	assert.False(t, allowlist.Allows(tcpAddr("192.168.101.8")))
	assert.False(t, allowlist.Allows(tcpAddr("192.168.104.1")))
	assert.False(t, allowlist.Allows(tcpAddr("2001:db8::1")))
	assert.False(t, allowlist.Allows(nil))
}

// A listener for both families reports an IPv4 client as ::ffff:a.b.c.d
func TestAllowlistMatchesAnIPv4AddressInsideIPv6(t *testing.T) {
	allowlist, err := ParseAllowlist("192.168.101.7")
	require.NoError(t, err)

	addr, err := net.ResolveTCPAddr("tcp", "[::ffff:192.168.101.7]:40000")
	require.NoError(t, err)

	assert.True(t, allowlist.Allows(addr))
}

func TestAllowlistRefusesAnEntryItCannotRead(t *testing.T) {
	_, err := ParseAllowlist("192.168.101.7, camera.local")
	assert.Error(t, err)
}
