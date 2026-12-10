package webadapters

import (
	"net/netip"
	"net/url"
	"strings"
	"syscall"

	"harness_cli/internal/apperrors/researcherrors"
)

// The only schemes, ports and networks the web fetcher uses (spec S31 R01, §4.3).
const (
	schemeHTTP      = "http"
	schemeHTTPS     = "https"
	portHTTP        = "80"
	portHTTPS       = "443"
	portNumberHTTP  = 80
	portNumberHTTPS = 443
	networkTCPv4    = "tcp4"
	networkTCPv6    = "tcp6"
	unknownAddress  = "unknown"
	unsupportedPort = "port"
)

// blockedAddressPrefixes are the special-purpose ranges that the netip helpers do not already refuse (§4.3).
var blockedAddressPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// IsPublicAddress reports whether an IP may be dialled: only public unicast addresses pass (§4.3).
func IsPublicAddress(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsValid() || address.IsUnspecified() || address.IsLoopback() || address.IsPrivate() {
		return false
	}
	if isLinkLocalOrMulticast(address) {
		return false
	}
	for _, blockedPrefix := range blockedAddressPrefixes {
		if blockedPrefix.Contains(address) {
			return false
		}
	}
	return true
}

// isLinkLocalOrMulticast reports whether an address is link-local or any kind of multicast.
func isLinkLocalOrMulticast(address netip.Addr) bool {
	return address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() || address.IsInterfaceLocalMulticast() || address.IsMulticast()
}

// checkPageURL parses a URL and refuses anything but an absolute http(s) URL with a host, no user info and
// a default port (R01). In test mode any port is allowed, so httptest servers can be reached.
func checkPageURL(pageURL string, allowLoopbackForTests bool) (*url.URL, error) {
	parsedURL, err := url.Parse(pageURL)
	if err != nil {
		return nil, researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedURL, "unparsable")
	}
	if parsedURL.Scheme != schemeHTTP && parsedURL.Scheme != schemeHTTPS {
		return nil, researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedURL, "scheme")
	}
	if strings.TrimSpace(parsedURL.Hostname()) == "" {
		return nil, researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedURL, "host")
	}
	if parsedURL.User != nil {
		return nil, researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedURL, "user info")
	}
	if !allowLoopbackForTests && !isDefaultWebPort(parsedURL.Port()) {
		return nil, researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedURL, unsupportedPort)
	}
	return parsedURL, nil
}

// isDefaultWebPort reports whether a URL port is empty, 80 or 443.
func isDefaultWebPort(port string) bool {
	return port == "" || port == portHTTP || port == portHTTPS
}

// dialGuard checks every resolved address before it is dialled (R02, D05). Its control method is the
// net.Dialer Control hook: it runs after DNS, so a host name cannot hide a private address.
type dialGuard struct {
	allowLoopbackForTests bool
}

// control is the net.Dialer Control function.
func (guard dialGuard) control(network string, address string, connection syscall.RawConn) error {
	return checkDialAddress(network, address, guard.allowLoopbackForTests)
}

// checkDialAddress refuses a dial unless it is TCP to a public address on port 80 or 443.
// The returned refusal names the dialled address; the fetcher swaps in the page URL.
func checkDialAddress(network string, address string, allowLoopbackForTests bool) error {
	if network != networkTCPv4 && network != networkTCPv6 {
		return researcherrors.NewErrPageFetchRefused(address, researcherrors.FetchRefusedBlockedAddress, network)
	}
	addressAndPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return researcherrors.NewErrPageFetchRefused(address, researcherrors.FetchRefusedBlockedAddress, unknownAddress)
	}
	dialledAddress := addressAndPort.Addr().Unmap()
	if allowLoopbackForTests && dialledAddress.IsLoopback() {
		return nil
	}
	if !IsPublicAddress(dialledAddress) {
		return researcherrors.NewErrPageFetchRefused(address, researcherrors.FetchRefusedBlockedAddress, dialledAddress.String())
	}
	port := addressAndPort.Port()
	if !allowLoopbackForTests && port != portNumberHTTP && port != portNumberHTTPS {
		return researcherrors.NewErrPageFetchRefused(address, researcherrors.FetchRefusedBlockedAddress, unsupportedPort)
	}
	return nil
}
