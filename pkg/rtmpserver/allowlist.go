package rtmpserver

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// Allowlist - the addresses that may connect to the RTMP server, to
// publish a stream or to watch one. The server has no login, so without
// a list anyone who reaches the port can do both.
//
// An empty list allows every address.
type Allowlist struct {
	prefixes []netip.Prefix
}

// ParseAllowlist reads a list of addresses (192.168.1.20) and networks
// (192.168.1.0/24), separated by commas or spaces
func ParseAllowlist(list string) (*Allowlist, error) {
	allowlist := &Allowlist{}

	for _, entry := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			allowlist.prefixes = append(allowlist.prefixes, prefix.Masked())
			continue
		}

		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("%q is neither an address nor a network", entry)
		}

		addr = addr.Unmap()
		allowlist.prefixes = append(allowlist.prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}

	return allowlist, nil
}

// Empty reports whether the list allows every address
func (allowlist *Allowlist) Empty() bool {
	return allowlist == nil || len(allowlist.prefixes) == 0
}

// Allows reports whether a connection from addr may be served. An
// address that cannot be read is refused when there is a list.
func (allowlist *Allowlist) Allows(addr net.Addr) bool {
	if allowlist.Empty() {
		return true
	}

	if addr == nil {
		return false
	}

	addrPort, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return false
	}

	ip := addrPort.Addr().Unmap()

	for _, prefix := range allowlist.prefixes {
		if prefix.Contains(ip) {
			return true
		}
	}

	return false
}

func (allowlist *Allowlist) String() string {
	if allowlist.Empty() {
		return "any"
	}

	entries := make([]string, len(allowlist.prefixes))
	for i, prefix := range allowlist.prefixes {
		entries[i] = prefix.String()
	}

	return strings.Join(entries, ", ")
}
