package netio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cloudapp3/vmbench/internal/netx"
)

const (
	NetworkIdentityProviderOK      = "ok"
	NetworkIdentityProviderPartial = "partial"
	NetworkIdentityProviderError   = "error"
	NetworkIdentityProviderSkipped = "skipped"

	NATStatusDirect     = "direct"
	NATStatusTranslated = "translated"
	NATStatusUnknown    = "unknown"
)

// LocalGlobalAddress is a non-loopback global-unicast address assigned to a
// local interface. RFC1918 and unique-local addresses are retained and marked
// private because they are useful evidence for the NAT heuristic.
type LocalGlobalAddress struct {
	Interface string `json:"interface"`
	Address   string `json:"address"`
	IPVersion string `json:"ip_version"`
	Private   bool   `json:"private"`
}

// PublicIPIdentity stores one observed public address and its coarse metadata.
type PublicIPIdentity struct {
	IP          string `json:"ip"`
	IPVersion   string `json:"ip_version"`
	ASN         int64  `json:"asn,omitempty"`
	Org         string `json:"org,omitempty"`
	ISP         string `json:"isp,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
}

// NetworkIdentityProviderResult records one independent evidence provider.
// Errors stay attached to the provider that produced them.
type NetworkIdentityProviderResult struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	IPVersion string `json:"ip_version,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

// NATHeuristic compares an observed public address with local global-unicast
// addresses. It is diagnostic evidence, not authoritative NAT detection.
type NATHeuristic struct {
	IPVersion string `json:"ip_version"`
	Status    string `json:"status"`
	Method    string `json:"method"`
	PublicIP  string `json:"public_ip,omitempty"`
	LocalIP   string `json:"local_ip,omitempty"`
	Reason    string `json:"reason"`
}

// NetworkIdentityResult stores local addresses, observed public identities,
// per-provider status, and an explicit NAT heuristic. It has no aggregate score.
type NetworkIdentityResult struct {
	LocalGlobalAddresses []LocalGlobalAddress            `json:"local_global_addresses,omitempty"`
	PublicIPv4           *PublicIPIdentity               `json:"public_ipv4,omitempty"`
	PublicIPv6           *PublicIPIdentity               `json:"public_ipv6,omitempty"`
	NAT                  []NATHeuristic                  `json:"nat,omitempty"`
	STUNNAT              *NATProbeEvidence               `json:"stun_nat,omitempty"`
	IPBGP                *IPBGPEvidence                  `json:"ip_bgp,omitempty"`
	OriginVerdict        *IPOriginVerdict                `json:"origin_verdict,omitempty"`
	CIDRNeighbors        *CIDRNeighborsEvidence          `json:"cidr_neighbors,omitempty"`
	IPv6Subnet           *IPv6SubnetInfo                 `json:"ipv6_subnet,omitempty"`
	Providers            []NetworkIdentityProviderResult `json:"providers"`
}

type publicIPMetadata struct {
	ASN         int64
	Org         string
	ISP         string
	Country     string
	CountryCode string
}

type networkIdentityDependencies struct {
	localAddresses   func() ([]LocalGlobalAddress, []error)
	publicIP         func(context.Context, string) (string, error)
	metadata         func(context.Context, string) (publicIPMetadata, error)
	stunNAT          func(context.Context, string) *NATProbeEvidence
	skipSTUNOnDirect bool
	ipBGP            func(context.Context, string) *IPBGPEvidence
	cidrNeighbors    func(context.Context, string) *CIDRNeighborsEvidence
	ipv6Subnet       func(context.Context, string) *IPv6SubnetInfo
}

type identityFamilyResult struct {
	identity  *PublicIPIdentity
	providers []NetworkIdentityProviderResult
}

// ProbeNetworkIdentity gathers network identity evidence for v4, v6, or dual.
// A non-nil result is returned with provider errors whenever partial evidence is
// available.
func ProbeNetworkIdentity(ctx context.Context, ipVersion string) (*NetworkIdentityResult, error) {
	return probeNetworkIdentity(ctx, ipVersion, networkIdentityDependencies{
		localAddresses:   collectLocalGlobalAddresses,
		publicIP:         queryPublicIP,
		metadata:         queryPublicIPMetadata,
		stunNAT:          ProbeNATType,
		skipSTUNOnDirect: true,
		ipBGP:            ProbeIPBGP,
		cidrNeighbors:    ProbeCIDRNeighbors,
		ipv6Subnet:       ProbeIPv6Subnet,
	})
}

// ProbePublicIdentityLite observes only the public IPv4/IPv6 addresses and
// their ASN metadata (ipify + ipwho.is). Supplementary evidence — STUN NAT,
// RDAP/BGP ownership, CIDR neighbors, IPv6 subnet — is skipped so cheap
// surfaces (TUI dashboard) get an identity hint without the full probe
// budget. Offline returns a non-nil partial result plus an error.
func ProbePublicIdentityLite(ctx context.Context, ipVersion string) (*NetworkIdentityResult, error) {
	return probePublicIdentityLite(ctx, ipVersion, networkIdentityDependencies{
		localAddresses: collectLocalGlobalAddresses,
		publicIP:       queryPublicIP,
		metadata:       queryPublicIPMetadata,
	})
}

func probePublicIdentityLite(ctx context.Context, ipVersion string, deps networkIdentityDependencies) (*NetworkIdentityResult, error) {
	// Defensive: the lite probe must never trigger supplementary providers,
	// even when a caller (or a future refactor) wires them.
	deps.stunNAT = nil
	deps.ipBGP = nil
	deps.cidrNeighbors = nil
	deps.ipv6Subnet = nil
	return probeNetworkIdentity(ctx, ipVersion, deps)
}

func probeNetworkIdentity(ctx context.Context, ipVersion string, deps networkIdentityDependencies) (*NetworkIdentityResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	families, err := identityFamilies(ipVersion)
	if err != nil {
		return &NetworkIdentityResult{}, err
	}
	if deps.localAddresses == nil || deps.publicIP == nil || deps.metadata == nil {
		return &NetworkIdentityResult{}, errors.New("network identity: incomplete probe dependencies")
	}

	result := &NetworkIdentityResult{}
	localAddresses, localErrors := deps.localAddresses()
	result.LocalGlobalAddresses = localAddresses
	localStatus := NetworkIdentityProviderOK
	localError := ""
	if len(localErrors) > 0 {
		messages := make([]string, 0, len(localErrors))
		for _, item := range localErrors {
			if item != nil {
				messages = append(messages, item.Error())
			}
		}
		localError = strings.Join(messages, "; ")
		if len(localAddresses) > 0 {
			localStatus = NetworkIdentityProviderPartial
		} else {
			localStatus = NetworkIdentityProviderError
		}
	}
	result.Providers = append(result.Providers, NetworkIdentityProviderResult{
		ID:     "local_interfaces",
		Kind:   "local_addresses",
		Status: localStatus,
		Error:  localError,
	})

	familyResults := make([]identityFamilyResult, len(families))
	var done = make(chan struct{}, len(families))
	for idx, family := range families {
		go func(index int, version string) {
			familyResults[index] = probeIdentityFamily(ctx, version, deps)
			done <- struct{}{}
		}(idx, family)
	}
	for range families {
		<-done
	}

	publicCount := 0
	for idx, family := range families {
		familyResult := familyResults[idx]
		result.Providers = append(result.Providers, familyResult.providers...)
		if familyResult.identity != nil {
			publicCount++
			switch family {
			case "v4":
				result.PublicIPv4 = familyResult.identity
			case "v6":
				result.PublicIPv6 = familyResult.identity
			}
		}
		result.NAT = append(result.NAT, buildNATHeuristic(family, familyResult.identity, localAddresses, localStatus))
	}

	// Run supplementary probes concurrently instead of stacking their timeouts
	// end-to-end. When every observed public IP is directly bound to a local
	// interface, skip multi-server RFC 5780 STUN NAT probing immediately.
	primaryIdentity := primaryPublicIdentity(result)
	var suppWG sync.WaitGroup

	if deps.stunNAT != nil {
		if deps.skipSTUNOnDirect && allObservedNATDirect(result.NAT) {
			result.STUNNAT = DirectInterfaceNATEvidence()
		} else {
			suppWG.Add(1)
			go func() {
				defer suppWG.Done()
				result.STUNNAT = deps.stunNAT(ctx, ipVersion)
			}()
		}
	}
	if deps.ipBGP != nil && primaryIdentity != nil {
		ip := primaryIdentity.IP
		suppWG.Add(1)
		go func() {
			defer suppWG.Done()
			result.IPBGP = deps.ipBGP(ctx, ip)
		}()
	}
	if deps.cidrNeighbors != nil && result.PublicIPv4 != nil {
		ip4 := result.PublicIPv4.IP
		suppWG.Add(1)
		go func() {
			defer suppWG.Done()
			result.CIDRNeighbors = deps.cidrNeighbors(ctx, ip4)
		}()
	}
	if deps.ipv6Subnet != nil && result.PublicIPv6 != nil {
		ip6 := result.PublicIPv6.IP
		suppWG.Add(1)
		go func() {
			defer suppWG.Done()
			result.IPv6Subnet = deps.ipv6Subnet(ctx, ip6)
		}()
	}
	suppWG.Wait()

	if primaryIdentity != nil {
		regCountry, rirName, orgName := "", "", firstNonEmpty(primaryIdentity.Org, primaryIdentity.ISP)
		if result.IPBGP != nil {
			regCountry = result.IPBGP.Country
			rirName = result.IPBGP.RIR
			if result.IPBGP.NetworkName != "" {
				orgName = result.IPBGP.NetworkName + " " + orgName
			}
		}
		result.OriginVerdict = EvaluateIPOrigin(primaryIdentity.CountryCode, regCountry, rirName, primaryIdentity.ASN, orgName, false)
	}

	if err := ctx.Err(); err != nil {
		return result, fmt.Errorf("network identity: %w", err)
	}
	if publicCount == 0 {
		return result, errors.New("network identity: no requested public IP could be observed")
	}
	return result, nil
}

// primaryPublicIdentity prefers the observed IPv4 identity and falls back to
// IPv6, mirroring the v4-first convention of the other network probes.
func allObservedNATDirect(entries []NATHeuristic) bool {
	observed := 0
	for _, entry := range entries {
		if strings.TrimSpace(entry.PublicIP) == "" {
			continue
		}
		observed++
		if entry.Status != NATStatusDirect {
			return false
		}
	}
	return observed > 0
}

func primaryPublicIdentity(result *NetworkIdentityResult) *PublicIPIdentity {
	if result == nil {
		return nil
	}
	if result.PublicIPv4 != nil {
		return result.PublicIPv4
	}
	return result.PublicIPv6
}

func probeIdentityFamily(ctx context.Context, family string, deps networkIdentityDependencies) identityFamilyResult {
	publicProvider := NetworkIdentityProviderResult{
		ID:        "ipify_" + family,
		Kind:      "public_ip",
		IPVersion: family,
		Status:    NetworkIdentityProviderError,
	}
	metadataProvider := NetworkIdentityProviderResult{
		ID:        "ipwhois_" + family,
		Kind:      "metadata",
		IPVersion: family,
		Status:    NetworkIdentityProviderSkipped,
	}

	publicIP, err := deps.publicIP(ctx, family)
	if err != nil {
		publicProvider.Error = err.Error()
		metadataProvider.Error = "public IP unavailable"
		return identityFamilyResult{providers: []NetworkIdentityProviderResult{publicProvider, metadataProvider}}
	}
	parsed := net.ParseIP(strings.TrimSpace(publicIP))
	if parsed == nil || (family == "v4" && parsed.To4() == nil) || (family == "v6" && parsed.To4() != nil) {
		publicProvider.Error = fmt.Sprintf("provider returned invalid %s address %q", family, publicIP)
		metadataProvider.Error = "public IP unavailable"
		return identityFamilyResult{providers: []NetworkIdentityProviderResult{publicProvider, metadataProvider}}
	}
	publicIP = parsed.String()
	publicProvider.Status = NetworkIdentityProviderOK
	identity := &PublicIPIdentity{IP: publicIP, IPVersion: family}

	metadata, err := deps.metadata(ctx, publicIP)
	if err != nil {
		metadataProvider.Status = NetworkIdentityProviderError
		metadataProvider.Error = err.Error()
		return identityFamilyResult{identity: identity, providers: []NetworkIdentityProviderResult{publicProvider, metadataProvider}}
	}
	metadataProvider.Status = NetworkIdentityProviderOK
	identity.ASN = metadata.ASN
	identity.Org = strings.TrimSpace(metadata.Org)
	identity.ISP = strings.TrimSpace(metadata.ISP)
	identity.Country = strings.TrimSpace(metadata.Country)
	identity.CountryCode = strings.ToUpper(strings.TrimSpace(metadata.CountryCode))
	return identityFamilyResult{identity: identity, providers: []NetworkIdentityProviderResult{publicProvider, metadataProvider}}
}

func identityFamilies(value string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "v4", "ipv4", "4":
		return []string{"v4"}, nil
	case "v6", "ipv6", "6":
		return []string{"v6"}, nil
	case "dual", "both":
		return []string{"v4", "v6"}, nil
	default:
		return nil, fmt.Errorf("network identity: unsupported IP version %q", value)
	}
}

func collectLocalGlobalAddresses() ([]LocalGlobalAddress, []error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, []error{err}
	}

	seen := make(map[string]struct{})
	out := make([]LocalGlobalAddress, 0)
	errs := make([]error, 0)
	for _, item := range interfaces {
		if item.Flags&net.FlagLoopback != 0 || item.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, err := item.Addrs()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", item.Name, err))
			continue
		}
		for _, address := range addresses {
			ipText := address.String()
			if host, _, err := net.ParseCIDR(ipText); err == nil {
				ipText = host.String()
			} else if host, _, err := net.SplitHostPort(ipText); err == nil {
				ipText = strings.Trim(host, "[]")
			}
			ip := net.ParseIP(strings.TrimSpace(ipText))
			if ip == nil || !ip.IsGlobalUnicast() {
				continue
			}
			family := "v6"
			if ip.To4() != nil {
				family = "v4"
			}
			normalized := ip.String()
			key := item.Name + "\x00" + normalized
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, LocalGlobalAddress{
				Interface: item.Name,
				Address:   normalized,
				IPVersion: family,
				Private:   ip.IsPrivate(),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IPVersion != out[j].IPVersion {
			return out[i].IPVersion < out[j].IPVersion
		}
		if out[i].Interface != out[j].Interface {
			return out[i].Interface < out[j].Interface
		}
		return out[i].Address < out[j].Address
	})
	return out, errs
}

func queryPublicIP(ctx context.Context, family string) (string, error) {
	endpoint := "https://api4.ipify.org"
	if family == "v6" {
		endpoint = "https://api6.ipify.org"
	}
	return queryPublicIPFromURL(ctx, netx.NewHTTPClient(8*time.Second), endpoint, family)
}

func queryPublicIPFromURL(ctx context.Context, client *http.Client, endpoint, family string) (string, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/plain")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(body))
	ip := net.ParseIP(value)
	if ip == nil || (family == "v4" && ip.To4() == nil) || (family == "v6" && ip.To4() != nil) {
		return "", fmt.Errorf("invalid %s address %q", family, value)
	}
	return ip.String(), nil
}

type ipWhoIsResponse struct {
	Success     bool   `json:"success"`
	Message     string `json:"message"`
	IP          string `json:"ip"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Connection  struct {
		ASN int64  `json:"asn"`
		Org string `json:"org"`
		ISP string `json:"isp"`
	} `json:"connection"`
}

func queryPublicIPMetadata(ctx context.Context, ip string) (publicIPMetadata, error) {
	endpoint := "https://ipwho.is/" + url.PathEscape(ip)
	return queryPublicIPMetadataFromURL(ctx, netx.NewHTTPClient(8*time.Second), endpoint, ip)
}

func queryPublicIPMetadataFromURL(ctx context.Context, client *http.Client, endpoint, expectedIP string) (publicIPMetadata, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return publicIPMetadata{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return publicIPMetadata{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return publicIPMetadata{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var data ipWhoIsResponse
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if err := decoder.Decode(&data); err != nil {
		return publicIPMetadata{}, err
	}
	if !data.Success {
		return publicIPMetadata{}, fmt.Errorf("provider failure: %s", strings.TrimSpace(data.Message))
	}
	returnedIP := net.ParseIP(strings.TrimSpace(data.IP))
	wantedIP := net.ParseIP(strings.TrimSpace(expectedIP))
	if returnedIP == nil || wantedIP == nil || !returnedIP.Equal(wantedIP) {
		return publicIPMetadata{}, fmt.Errorf("provider returned mismatched address %q", data.IP)
	}
	if data.Connection.ASN <= 0 || strings.TrimSpace(data.Connection.Org) == "" || strings.TrimSpace(data.CountryCode) == "" {
		return publicIPMetadata{}, errors.New("provider returned incomplete ASN/org/country metadata")
	}
	return publicIPMetadata{
		ASN:         data.Connection.ASN,
		Org:         data.Connection.Org,
		ISP:         data.Connection.ISP,
		Country:     data.Country,
		CountryCode: data.CountryCode,
	}, nil
}

func buildNATHeuristic(family string, identity *PublicIPIdentity, local []LocalGlobalAddress, localStatus string) NATHeuristic {
	const method = "public_ip_vs_local_global_unicast"
	result := NATHeuristic{
		IPVersion: family,
		Status:    NATStatusUnknown,
		Method:    method,
		Reason:    "public IP unavailable",
	}
	if identity == nil {
		return result
	}
	result.PublicIP = identity.IP
	candidates := make([]LocalGlobalAddress, 0)
	for _, item := range local {
		if item.IPVersion != family {
			continue
		}
		candidates = append(candidates, item)
		if net.ParseIP(item.Address).Equal(net.ParseIP(identity.IP)) {
			result.Status = NATStatusDirect
			result.LocalIP = item.Address
			result.Reason = "observed public IP is assigned to a local interface"
			return result
		}
	}
	if localStatus != NetworkIdentityProviderOK {
		result.Reason = "local interface evidence is incomplete"
		return result
	}
	if len(candidates) == 0 {
		result.Reason = "no local global-unicast address was detected for this IP version"
		return result
	}
	result.Status = NATStatusTranslated
	result.LocalIP = candidates[0].Address
	result.Reason = "observed public IP is not assigned to a local interface"
	return result
}
