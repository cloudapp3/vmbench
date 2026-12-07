package netio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cloudapp3/vmbench/bench"
	"github.com/cloudapp3/vmbench/internal/netx"
)

// IPBasicInfo stores coarse public IP metadata.
type IPBasicInfo struct {
	Source      string `json:"source,omitempty"`
	IP          string `json:"ip,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	ASN         int64  `json:"asn,omitempty"`
	Org         string `json:"org,omitempty"`
	ISP         string `json:"isp,omitempty"`
	Hosting     bool   `json:"hosting,omitempty"`
	Proxy       bool   `json:"proxy,omitempty"`
	Error       string `json:"error,omitempty"`
}

// IPRiskSummary stores risk heuristics and DNSBL findings.
type IPRiskSummary struct {
	RiskLevel           string   `json:"risk_level,omitempty"`
	Summary             string   `json:"summary,omitempty"`
	DNSBLSupported      bool     `json:"dnsbl_supported"`
	DNSBLTool           string   `json:"dnsbl_tool,omitempty"`
	DNSBLMessage        string   `json:"dnsbl_message,omitempty"`
	DNSBLListedCount    int      `json:"dnsbl_listed_count,omitempty"`
	DNSBLListed         []string `json:"dnsbl_listed,omitempty"`
	ExtendedDNSBLListed []string `json:"extended_dnsbl_listed,omitempty"`
}

// PortProbe stores one outbound email port probe.
type PortProbe struct {
	Port      int     `json:"port,omitempty"`
	Title     string  `json:"title,omitempty"`
	Supported bool    `json:"supported"`
	Status    string  `json:"status,omitempty"`
	Target    string  `json:"target,omitempty"`
	Method    string  `json:"method,omitempty"`
	LatencyMs float64 `json:"latency_ms,omitempty"`
	Message   string  `json:"message,omitempty"`
}

// IPScore stores a normalized summary score.
type IPScore struct {
	Total    int    `json:"total"`
	MaxTotal int    `json:"max_total"`
	Level    string `json:"level"`
}

// IPQualityResult stores structured IP quality assessment output.
type IPQualityResult struct {
	BasicInfo     *IPBasicInfo           `json:"basic_info,omitempty"`
	OriginVerdict *IPOriginVerdict       `json:"origin_verdict,omitempty"`
	Usage         *IPUsageClassification `json:"usage,omitempty"`
	Databases     []IPDatabaseAssessment `json:"databases,omitempty"`
	RiskFactors   *IPRiskFactors         `json:"risk_factors,omitempty"`
	IPAPIIS       *IPAPIISInfo           `json:"ipapi_is,omitempty"`
	SecurityCheck *SecurityCheckResult   `json:"securitycheck,omitempty"`
	Sources       []IPSourceStatus       `json:"sources,omitempty"`
	RiskSummary   *IPRiskSummary         `json:"risk_summary,omitempty"`
	Port25        *PortProbe             `json:"port_25,omitempty"`
	MailPorts     []PortProbe            `json:"mail_ports,omitempty"`
	Score         *IPScore               `json:"score,omitempty"`
}

// IPSourceStatus records the state of one evidence source.
type IPSourceStatus struct {
	Source  string `json:"source"`
	Status  string `json:"status"` // ok | unavailable | error
	Message string `json:"message,omitempty"`
}

type dnsblCheckResult struct {
	Listed  []string
	Checked int
	Errors  []string
}

type ipQualityDependencies struct {
	queryInfo        func(context.Context) (*IPBasicInfo, riskFlags, error)
	publicIP         func(context.Context) (string, error)
	checkDNSBL       func(context.Context, string) dnsblCheckResult
	mailPorts        func(context.Context, []int) []PortProbe
	queryIPAPIIS     func(context.Context, string) *IPAPIISInfo
	queryMultiDB     func(context.Context, string, int64, *IPBasicInfo, riskFlags, *IPAPIISInfo, []string) *IPMultiDBEvidence
	runSecurityCheck func(context.Context) *SecurityCheckResult
}

// IPQualityOptions selects the evidence sources for the probe.
type IPQualityOptions struct {
	// Sources lists enabled sources; empty defaults to builtin only.
	// builtin = ip-api.com + ipapi.is ownership cross-check + DNSBL + ports.
	// securitycheck = additionally runs the opt-in external binary.
	Sources []string
	// PreprobedMailPorts optionally supplies mail-port probe results already
	// collected in the same checkup run so portquiz.net:25 is not queried twice.
	PreprobedMailPorts []PortProbe
}

// HasSource reports whether a source is enabled.
func (opts IPQualityOptions) HasSource(source string) bool {
	if len(opts.Sources) == 0 {
		return source == IPSourceBuiltin
	}
	for _, value := range opts.Sources {
		if strings.EqualFold(strings.TrimSpace(value), source) {
			return true
		}
	}
	return false
}

// ValidateIPSources reports unknown source names.
func ValidateIPSources(sources []string) error {
	for _, value := range sources {
		normalized := strings.ToLower(strings.TrimSpace(value))
		switch normalized {
		case IPSourceBuiltin, IPSourceSecurityCheck:
		default:
			return fmt.Errorf("unknown IP quality source %q (valid: %s, %s)", value, IPSourceBuiltin, IPSourceSecurityCheck)
		}
	}
	return nil
}

// ProbeIPQuality performs the structured IP quality assessment with the
// default builtin sources.
func ProbeIPQuality(ctx context.Context) (*IPQualityResult, error) {
	return ProbeIPQualityWithOptions(ctx, IPQualityOptions{})
}

// ProbeIPQualityWithOptions performs the assessment with selected sources.
func ProbeIPQualityWithOptions(ctx context.Context, opts IPQualityOptions) (*IPQualityResult, error) {
	if err := ValidateIPSources(opts.Sources); err != nil {
		return nil, err
	}
	return probeIPQuality(ctx, ipQualityDependencies{
		queryInfo:        queryIPAPIInfo,
		publicIP:         getPublicIP,
		checkDNSBL:       checkDNSBL,
		mailPorts:        ProbeMailPorts,
		queryIPAPIIS:     queryIPAPIIS,
		queryMultiDB:     queryBuiltinMultiDB,
		runSecurityCheck: runSecurityCheck,
	}, opts)
}

func probeIPQuality(ctx context.Context, deps ipQualityDependencies, opts IPQualityOptions) (*IPQualityResult, error) {
	result := &IPQualityResult{}
	info, flags, err := deps.queryInfo(ctx)
	if err != nil {
		result.BasicInfo = &IPBasicInfo{Source: "ip-api.com", Error: err.Error()}
		return result, fmt.Errorf("ip quality: IP metadata unavailable: %w", err)
	}
	if info == nil {
		return result, fmt.Errorf("ip quality: IP metadata unavailable: empty response")
	}
	result.BasicInfo = info

	publicIP := strings.TrimSpace(info.IP)
	if parsed := net.ParseIP(publicIP); parsed == nil || parsed.To4() == nil {
		publicIP, err = deps.publicIP(ctx)
		if err != nil {
			return result, fmt.Errorf("ip quality: public IPv4 unavailable: %w", err)
		}
		publicIP = strings.TrimSpace(publicIP)
		parsed := net.ParseIP(publicIP)
		if parsed == nil || parsed.To4() == nil {
			return result, fmt.Errorf("ip quality: public IPv4 unavailable: invalid address %q", publicIP)
		}
		info.IP = parsed.String()
	}

	// Run DNSBL, ipapi.is, multi-DB HTTP queries, port-25 check, and optional
	// securityCheck concurrently instead of chaining 5 network waits in series.
	var (
		dnsbl         dnsblCheckResult
		ipapiis       *IPAPIISInfo
		multi         *IPMultiDBEvidence
		securityCheck *SecurityCheckResult
		mailPorts     []PortProbe
		outerWG       sync.WaitGroup
	)

	outerWG.Add(1)
	go func() {
		defer outerWG.Done()
		var subWG sync.WaitGroup
		subWG.Add(1)
		go func() {
			defer subWG.Done()
			dnsbl = deps.checkDNSBL(ctx, publicIP)
		}()
		if deps.queryIPAPIIS != nil {
			subWG.Add(1)
			go func() {
				defer subWG.Done()
				ipapiis = deps.queryIPAPIIS(ctx, publicIP)
			}()
		}
		subWG.Wait()
		if dnsbl.Checked == len(dnsblZones) && deps.queryMultiDB != nil {
			multi = deps.queryMultiDB(ctx, publicIP, info.ASN, info, flags, ipapiis, dnsbl.Listed)
		}
	}()

	if opts.HasSource(IPSourceSecurityCheck) && deps.runSecurityCheck != nil {
		outerWG.Add(1)
		go func() {
			defer outerWG.Done()
			securityCheck = deps.runSecurityCheck(ctx)
		}()
	}

	outerWG.Add(1)
	go func() {
		defer outerWG.Done()
		if len(opts.PreprobedMailPorts) > 0 {
			for _, p := range opts.PreprobedMailPorts {
				if p.Port == 25 {
					mailPorts = []PortProbe{p}
					return
				}
			}
		}
		if deps.mailPorts != nil {
			mailPorts = deps.mailPorts(ctx, []int{25})
		}
	}()

	outerWG.Wait()

	dnsblMessage := ""
	if len(dnsbl.Errors) > 0 {
		dnsblMessage = strings.Join(dnsbl.Errors, "; ")
	}
	if dnsbl.Checked != len(dnsblZones) {
		if dnsblMessage == "" {
			dnsblMessage = fmt.Sprintf("only %d/%d DNSBL zones returned a conclusive result", dnsbl.Checked, len(dnsblZones))
		}
		result.RiskSummary = &IPRiskSummary{
			DNSBLSupported: false,
			DNSBLTool:      "dnsbl",
			DNSBLMessage:   dnsblMessage,
		}
		return result, fmt.Errorf("ip quality: DNSBL unavailable (%d/%d zones checked): %s", dnsbl.Checked, len(dnsblZones), dnsblMessage)
	}

	score := 100
	if flags.proxy {
		score -= 18
	}
	if flags.hosting {
		score -= 6
	}

	listed := dnsbl.Listed
	if len(listed) > 0 {
		deduct := len(listed) * 12
		if deduct > 30 {
			deduct = 30
		}
		score -= deduct
	}

	// Supplementary evidence sources. They never gate the probe or change the
	// 0-100 score; availability and findings are recorded as structured status.
	result.Sources = append(result.Sources, IPSourceStatus{Source: IPSourceBuiltin, Status: "ok"})
	var ownershipNote string
	regCountry := ""
	rirHint := ""
	anycastFlag := false
	if ipapiis != nil {
		result.IPAPIIS = ipapiis
		status := "ok"
		message := ""
		if !ipapiis.Supported {
			status = "unavailable"
			message = ipapiis.Message
		} else {
			ownershipNote = ipapiis.CrossCheck(info)
			regCountry = firstNonEmpty(ipapiis.ASNCountry, ipapiis.CompanyCountry)
			rirHint = ipapiis.RIR
			anycastFlag = ipapiis.IsAnycast
		}
		result.Sources = append(result.Sources, IPSourceStatus{Source: "ipapi.is", Status: status, Message: message})
	}
	if multi != nil {
		result.Usage = multi.Usage
		result.Databases = multi.Databases
		result.RiskFactors = multi.RiskFactors
		if regCountry == "" && multi.RIRCountry != "" {
			regCountry = multi.RIRCountry
		}
		if multi.IsAnycast {
			anycastFlag = true
		}
		for _, db := range multi.Databases {
			if db.Database == "ip-api" {
				continue
			}
			result.Sources = append(result.Sources, IPSourceStatus{
				Source:  strings.ToLower(strings.ReplaceAll(db.Database, " ", "_")),
				Status:  db.Status,
				Message: db.Message,
			})
		}
	}
	result.OriginVerdict = EvaluateIPOrigin(info.CountryCode, regCountry, rirHint, info.ASN, firstNonEmpty(info.Org, info.ISP), anycastFlag)
	if securityCheck != nil {
		result.SecurityCheck = securityCheck
		result.Sources = append(result.Sources, IPSourceStatus{
			Source:  IPSourceSecurityCheck,
			Status:  securityCheck.Status,
			Message: securityCheck.Message,
		})
	}

	var port25 *PortProbe
	found25Open := false
	port25Status := "unknown"
	port25Conclusive := false
	for idx := range mailPorts {
		if mailPorts[idx].Port == 25 {
			cp := mailPorts[idx]
			port25 = &cp
			port25Status = firstNonEmpty(strings.ToLower(strings.TrimSpace(cp.Status)), "unknown")
			switch port25Status {
			case MailPortStatusOpen:
				found25Open = true
				port25Conclusive = true
			case MailPortStatusRefused, MailPortStatusTimeout:
				port25Conclusive = true
			}
		}
	}
	result.Port25 = port25
	result.MailPorts = mailPorts

	evidenceSummary := make([]string, 0, 4)
	if flags.proxy {
		evidenceSummary = append(evidenceSummary, "proxy detected")
	}
	if flags.hosting {
		evidenceSummary = append(evidenceSummary, "hosting ASN")
	}
	if len(listed) > 0 {
		evidenceSummary = append(evidenceSummary, fmt.Sprintf("dnsbl listed x%d", len(listed)))
	}
	if strings.Contains(ownershipNote, "mismatch") {
		evidenceSummary = append(evidenceSummary, "ownership: "+ownershipNote)
	}
	if !port25Conclusive {
		evidenceSummary = append(evidenceSummary, "port25 "+port25Status)
		result.RiskSummary = &IPRiskSummary{
			Summary:          strings.Join(evidenceSummary, " · "),
			DNSBLSupported:   true,
			DNSBLTool:        "dnsbl",
			DNSBLMessage:     dnsblMessage,
			DNSBLListedCount: len(listed),
			DNSBLListed:      listed,
		}
		detail := port25Status
		if port25 != nil && strings.TrimSpace(port25.Message) != "" {
			detail += ": " + strings.TrimSpace(port25.Message)
		}
		return result, fmt.Errorf("ip quality: port 25 probe inconclusive: %s", detail)
	}
	if !found25Open {
		score -= 5
	}
	if score < 0 {
		score = 0
	}

	level := scoreLevel(score)
	summary := append([]string{fmt.Sprintf("score %d/100", score)}, evidenceSummary...)
	if !found25Open {
		summary = append(summary, "port25 "+port25Status)
	}

	result.RiskSummary = &IPRiskSummary{
		RiskLevel:        strings.ToLower(level),
		Summary:          strings.Join(summary, " · "),
		DNSBLSupported:   true,
		DNSBLTool:        "dnsbl",
		DNSBLMessage:     dnsblMessage,
		DNSBLListedCount: len(listed),
		DNSBLListed:      listed,
	}
	result.Score = &IPScore{Total: score, MaxTotal: 100, Level: level}
	return result, nil
}

// ipQualityWorkload checks IP reputation, DNSBL listings, and email port availability.
type ipQualityWorkload struct {
	detail  string
	score   int // 0-100
	elapsed time.Duration
}

// NewIPQualityWorkload creates an IP quality assessment benchmark.
func NewIPQualityWorkload() bench.Workload {
	return &ipQualityWorkload{}
}

func (w *ipQualityWorkload) Name() string     { return "Net IP Quality" }
func (w *ipQualityWorkload) Category() string { return bench.CategoryNetwork }
func (w *ipQualityWorkload) Description() string {
	return "IP reputation / DNSBL / mail port detection"
}
func (w *ipQualityWorkload) Validate() error  { return nil }
func (w *ipQualityWorkload) SkipWarmup() bool { return true }
func (w *ipQualityWorkload) MaxIterations() int {
	return 1
}

func (w *ipQualityWorkload) Throughput(int64, time.Duration) (float64, string) {
	return float64(w.score), "/100"
}

func (w *ipQualityWorkload) Detail() string { return w.detail }

func (w *ipQualityWorkload) Run(ctx context.Context) (time.Duration, int64, error) {
	if w.detail != "" {
		return w.elapsed, int64(w.score), nil
	}
	start := time.Now()
	result, err := ProbeIPQuality(ctx)
	w.elapsed = time.Since(start)
	if err != nil {
		return 0, 0, err
	}
	if result.Score != nil {
		w.score = result.Score.Total
	}
	parts := make([]string, 0, 4)
	if result.BasicInfo != nil {
		parts = append(parts, fmt.Sprintf("IP:%s %s %s", result.BasicInfo.IP, result.BasicInfo.CountryCode, firstNonEmpty(result.BasicInfo.ISP, result.BasicInfo.Org)))
	}
	if result.RiskSummary != nil {
		parts = append(parts, result.RiskSummary.Summary)
	}
	if len(result.MailPorts) > 0 {
		portParts := make([]string, 0, len(result.MailPorts))
		for _, p := range result.MailPorts {
			portParts = append(portParts, fmt.Sprintf("%d:%s", p.Port, strings.ToUpper(firstNonEmpty(p.Status, "unknown"))))
		}
		parts = append(parts, "Ports:"+strings.Join(portParts, ","))
	}
	w.detail = strings.Join(parts, " | ")
	return w.elapsed, int64(w.score), nil
}

// --- IP API ---

type ipAPIResponse struct {
	Status      string `json:"status"`
	Message     string `json:"message"`
	IP          string `json:"query"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	ISP         string `json:"isp"`
	Org         string `json:"org"`
	AS          string `json:"as"`
	Hosting     bool   `json:"hosting"`
	Proxy       bool   `json:"proxy"`
}

type riskFlags struct {
	proxy   bool
	hosting bool
}

var asnRe = regexp.MustCompile(`AS(\d+)`)

func queryIPAPIInfo(ctx context.Context) (*IPBasicInfo, riskFlags, error) {
	info, flags, err := queryIPAPIPrimary(ctx)
	if err == nil && info != nil {
		return info, flags, nil
	}
	// HTTPS fallback via ipwho.is when plaintext ip-api.com is blocked or rate-limited (429).
	fbInfo, fbFlags, fbErr := queryIPWhoisFallback(ctx)
	if fbErr == nil && fbInfo != nil {
		return fbInfo, fbFlags, nil
	}
	return nil, riskFlags{}, err
}

func queryIPAPIPrimary(ctx context.Context) (*IPBasicInfo, riskFlags, error) {
	ctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://ip-api.com/json/?fields=status,query,country,countryCode,isp,org,as,hosting,proxy", nil)
	resp, err := netx.NewHTTPClient(3500 * time.Millisecond).Do(req)
	if err != nil {
		return nil, riskFlags{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return nil, riskFlags{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, riskFlags{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var data ipAPIResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, riskFlags{}, err
	}
	if data.Status != "success" {
		return nil, riskFlags{}, fmt.Errorf("status %s: %s", data.Status, strings.TrimSpace(data.Message))
	}
	asn := int64(0)
	if m := asnRe.FindStringSubmatch(data.AS); len(m) > 1 {
		fmt.Sscan(m[1], &asn)
	}
	info := &IPBasicInfo{
		Source:      "ip-api.com",
		IP:          data.IP,
		Country:     data.Country,
		CountryCode: data.CountryCode,
		ASN:         asn,
		Org:         data.Org,
		ISP:         data.ISP,
		Hosting:     data.Hosting,
		Proxy:       data.Proxy,
	}
	return info, riskFlags{proxy: data.Proxy, hosting: data.Hosting}, nil
}

func queryIPWhoisFallback(ctx context.Context) (*IPBasicInfo, riskFlags, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipwho.is/", nil)
	if err != nil {
		return nil, riskFlags{}, err
	}
	resp, err := netx.NewHTTPClient(5 * time.Second).Do(req)
	if err != nil {
		return nil, riskFlags{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil {
		return nil, riskFlags{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, riskFlags{}, fmt.Errorf("ipwho.is HTTP %d", resp.StatusCode)
	}
	var data struct {
		Success     bool   `json:"success"`
		IP          string `json:"ip"`
		Country     string `json:"country"`
		CountryCode string `json:"country_code"`
		Connection  struct {
			ASN int64  `json:"asn"`
			Org string `json:"org"`
			ISP string `json:"isp"`
		} `json:"connection"`
		Security struct {
			Proxy   bool `json:"proxy"`
			Hosting bool `json:"hosting"`
		} `json:"security"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, riskFlags{}, err
	}
	if !data.Success || strings.TrimSpace(data.IP) == "" {
		return nil, riskFlags{}, errors.New("ipwho.is unsuccessful response")
	}
	info := &IPBasicInfo{
		Source:      "ipwho.is",
		IP:          data.IP,
		Country:     data.Country,
		CountryCode: data.CountryCode,
		ASN:         data.Connection.ASN,
		Org:         data.Connection.Org,
		ISP:         data.Connection.ISP,
		Hosting:     data.Security.Hosting,
		Proxy:       data.Security.Proxy,
	}
	return info, riskFlags{proxy: data.Security.Proxy, hosting: data.Security.Hosting}, nil
}

func getPublicIP(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api64.ipify.org", nil)
	if err != nil {
		return "", err
	}
	resp, err := netx.NewHTTPClient(5 * time.Second).Do(req)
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
	ip := strings.TrimSpace(string(body))
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("invalid address %q", ip)
	}
	return ip, nil
}

// --- DNSBL ---

var dnsblZones = []string{"zen.spamhaus.org", "bl.spamcop.net", "dnsbl.sorbs.net"}

func checkDNSBL(ctx context.Context, ip string) dnsblCheckResult {
	lookupHost := func(ctx context.Context, host string) ([]string, error) {
		addrs, err := netx.DefaultResolver().LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(addrs))
		for _, a := range addrs {
			out = append(out, a.IP.String())
		}
		return out, nil
	}
	return checkDNSBLWithLookup(ctx, ip, lookupHost)
}

func checkDNSBLWithLookup(ctx context.Context, ip string, lookup func(context.Context, string) ([]string, error)) dnsblCheckResult {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return dnsblCheckResult{Errors: []string{fmt.Sprintf("invalid IPv4 address %q", ip)}}
	}
	reversed := fmt.Sprintf("%s.%s.%s.%s", parts[3], parts[2], parts[1], parts[0])

	type zoneResult struct {
		zone    string
		listed  bool
		checked bool
		err     error
	}
	results := make([]zoneResult, len(dnsblZones))
	var wg sync.WaitGroup
	for i, zone := range dnsblZones {
		wg.Add(1)
		go func(idx int, zone string) {
			defer wg.Done()
			lookupCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
			addresses, err := lookup(lookupCtx, reversed+"."+zone)
			cancel()
			results[idx] = zoneResult{zone: zone, err: err}
			if err == nil {
				results[idx].checked = true
				results[idx].listed = len(addresses) > 0
				return
			}
			var dnsErr *net.DNSError
			if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
				results[idx].checked = true
				results[idx].err = nil
			}
		}(i, zone)
	}
	wg.Wait()

	out := dnsblCheckResult{}
	for _, result := range results {
		if result.checked {
			out.Checked++
			if result.listed {
				out.Listed = append(out.Listed, result.zone)
			}
			continue
		}
		if result.err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", result.zone, result.err))
		}
	}
	return out
}

func scoreLevel(score int) string {
	switch {
	case score >= 80:
		return "Excellent"
	case score >= 60:
		return "Good"
	case score >= 40:
		return "Fair"
	default:
		return "Poor"
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
