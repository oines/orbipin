package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A script needs both its program's host permission and a destination allowed
// by the server. Only the operator can open a particular LAN service.
type egressPolicy struct {
	lan        map[string]bool
	interfaces func() ([]net.Addr, error)
}

var (
	errInvalidTarget    = errors.New("fetch: invalid network destination")
	errRestrictedTarget = errors.New("fetch: restricted network destination")
	errOwnTarget        = errors.New("fetch: destination belongs to this server")
)

var publicFetchClient = (&egressPolicy{interfaces: net.InterfaceAddrs}).client()

// NewFetchClient creates the shared HTTP client for a deployment with LAN exceptions.
func NewFetchClient(allowLAN string) (*http.Client, error) {
	policy, err := parseEgress(allowLAN)
	if err != nil {
		return nil, err
	}
	return policy.client(), nil
}

func parseEgress(value string) (*egressPolicy, error) {
	policy := &egressPolicy{lan: map[string]bool{}, interfaces: net.InterfaceAddrs}
	if strings.TrimSpace(value) == "" {
		return policy, nil
	}
	for _, entry := range strings.Split(value, ",") {
		host, port, err := net.SplitHostPort(strings.TrimSpace(strings.ToLower(entry)))
		n, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil || n == 0 || strings.HasPrefix(host, ".") || !hostPattern.MatchString(host) || host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return nil, errors.New("-allow-lan requires comma-separated exact host:port entries")
		}
		if ip, err := netip.ParseAddr(host); err == nil && !ip.IsPrivate() {
			return nil, errors.New("-allow-lan only accepts private IP addresses or exact hostnames")
		}
		policy.lan[net.JoinHostPort(host, strconv.Itoa(int(n)))] = true
	}
	return policy, nil
}

func (p *egressPolicy) client() *http.Client {
	// Never inherit an environment proxy. It could resolve a different address
	// and bypass the connection-level policy.
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return p.dialer(address).DialContext(ctx, network, address)
		},
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           32,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{Transport: transport, Timeout: fetchTimeout}
}

func (p *egressPolicy) dialer(target string) *net.Dialer {
	// Control sees the actual numeric destination immediately before connect,
	// for every address the dialer tries. There is no separate DNS preflight.
	return &net.Dialer{Timeout: fetchTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		peer, err := netip.ParseAddrPort(address)
		if err != nil || peer.Port() == 0 || peer.Addr().Zone() != "" {
			return errInvalidTarget
		}
		ip := peer.Addr().Unmap()
		lanAllowed := ip.IsPrivate() && p.lan[strings.ToLower(target)] &&
			strings.HasSuffix(target, ":"+strconv.Itoa(int(peer.Port())))
		if !publicDestination(ip) && !lanAllowed {
			return errRestrictedTarget
		}
		local, err := p.interfaces()
		if err != nil {
			return errors.New("fetch: cannot validate local interfaces")
		}
		for _, addr := range local {
			var own net.IP
			switch a := addr.(type) {
			case *net.IPNet:
				own = a.IP
			case *net.IPAddr:
				own = a.IP
			}
			if localIP, ok := netip.AddrFromSlice(own); ok && localIP.Unmap() == ip {
				return errOwnTarget
			}
		}
		return nil
	}}
}

// IsGlobalUnicast also includes private, shared, reserved, transition,
// documentation and benchmark ranges. Exclude those explicitly.
var specialDestinations = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.31.196.0/24"),
	netip.MustParsePrefix("192.52.193.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.175.48.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2620:4f:8000::/48"),
	netip.MustParsePrefix("3fff::/20"),
}
var globalIPv6 = netip.MustParsePrefix("2000::/3")

func publicDestination(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !globalIPv6.Contains(ip)) {
		return false
	}
	for _, block := range specialDestinations {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

func validateFetchURL(u *url.URL, allowed []string) error {
	if u == nil || u.Hostname() == "" || u.User != nil {
		return errors.New("fetch: URL must have a host and no user information")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("fetch: only http and https are allowed")
	}
	if !hostAllowed(allowed, u.Hostname()) {
		return fmt.Errorf("fetch: host %q is not allowed by program permissions", u.Hostname())
	}
	return nil
}

func readMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func checkFetchRedirect(next *http.Request, via []*http.Request, allowed []string) error {
	if len(via) >= 5 {
		return errors.New("fetch: too many redirects")
	}
	if err := validateFetchURL(next.URL, allowed); err != nil {
		return err
	}
	if via[len(via)-1].URL.Scheme == "https" && next.URL.Scheme != "https" {
		return errors.New("fetch: insecure redirect")
	}
	for _, previous := range via {
		if previous.URL.Scheme == next.URL.Scheme && strings.EqualFold(previous.URL.Host, next.URL.Host) {
			continue
		}
		if !readMethod(previous.Method) || previous.Body != nil && previous.Body != http.NoBody {
			return errors.New("fetch: cannot redirect writes or request bodies to another origin")
		}
		// net/http copies the first request's headers on every hop. Strip
		// custom credentials and the automatically generated Referer again
		// after any origin change, including on a return to the first origin.
		next.Header = make(http.Header)
	}
	return nil
}
