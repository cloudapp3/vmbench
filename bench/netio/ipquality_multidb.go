package netio

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudapp3/vmbench/internal/netx"
)

const (
	multiDBQueryTimeout = 6 * time.Second
	multiDBMaxBodyBytes = 192 << 10
)

// Canonical normalized IP usage categories (matching industry ISP/Hosting/Business/Education taxonomy).
const (
	IPUsageISP        = "isp"
	IPUsageHosting    = "hosting"
	IPUsageBusiness   = "business"
	IPUsageEducation  = "education"
	IPUsageGovernment = "government"
	IPUsageMobile     = "mobile"
	IPUsageUnknown    = "unknown"
)

// IPUsageClassification separates ASN-level network registration type from the
// actual operating/holding company's usage type (e.g., carrier ASN vs rented
// datacenter/VPS hosting block).
type IPUsageClassification struct {
	ASNType           string `json:"asn_type"`                  // isp | hosting | business | education | government | mobile | unknown
	ASNTypeSource     string `json:"asn_type_source,omitempty"` // ipinfo | peeringdb | ip-api
	ASNName           string `json:"asn_name,omitempty"`
	CompanyType       string `json:"company_type"`                  // isp | hosting | business | education | government | unknown
	CompanyTypeSource string `json:"company_type_source,omitempty"` // ipinfo | scamalytics | ip-api
	CompanyName       string `json:"company_name,omitempty"`
	Consistent        bool   `json:"consistent"`
	MatchStatus       string `json:"match_status"` // consistent | mismatch | partial
}

// IPDatabaseAssessment captures one fraud/reputation database's verdict.
type IPDatabaseAssessment struct {
	Database    string `json:"database"`               // Scamalytics | IPinfo | IP2Location | PeeringDB | SANS ISC | StopForumSpam | ip-api
	Status      string `json:"status"`                 // ok | unavailable | rate_limited | error
	Score       string `json:"score,omitempty"`        // e.g. "0/100 (low)", "clean", "2 reports"
	RiskLevel   string `json:"risk_level,omitempty"`   // low | medium | high | very_high | clean
	ASNType     string `json:"asn_type,omitempty"`     // normalized usage type when reported
	CompanyType string `json:"company_type,omitempty"` // normalized company type when reported
	CountryCode string `json:"country_code,omitempty"`
	Proxy       *bool  `json:"proxy,omitempty"`
	VPN         *bool  `json:"vpn,omitempty"`
	Tor         *bool  `json:"tor,omitempty"`
	Hosting     *bool  `json:"hosting,omitempty"`
	Relay       *bool  `json:"relay,omitempty"`
	Abuser      *bool  `json:"abuser,omitempty"`
	Message     string `json:"message,omitempty"`
}

// IPRiskFactors aggregates which databases flagged each risk factor.
type IPRiskFactors struct {
	Proxy              []string `json:"proxy,omitempty"`
	VPN                []string `json:"vpn,omitempty"`
	Tor                []string `json:"tor,omitempty"`
	Hosting            []string `json:"hosting,omitempty"`
	Relay              []string `json:"relay,omitempty"`
	Abuser             []string `json:"abuser,omitempty"`
	ExternalBlacklists []string `json:"external_blacklists,omitempty"`
}

// IPMultiDBEvidence bundles dual usage classification, per-database fraud scores,
// and cross-database risk factor consensus.
type IPMultiDBEvidence struct {
	Usage       *IPUsageClassification `json:"usage,omitempty"`
	Databases   []IPDatabaseAssessment `json:"databases,omitempty"`
	RiskFactors *IPRiskFactors         `json:"risk_factors,omitempty"`
	RIRCountry  string                 `json:"rir_country,omitempty"`
	IsAnycast   bool                   `json:"is_anycast,omitempty"`
}

type multiDBEndpoints struct {
	scamalyticsURL   string // default https://scamalytics.com/ip/
	ipinfoWidgetURL  string // default https://ipinfo.io/widget/demo/
	ip2locationURL   string // default https://api.ip2location.io/
	peeringdbNetURL  string // default https://www.peeringdb.com/api/net
	sansISCURL       string // default https://isc.sans.edu/api/ip/
	stopForumSpamURL string // default https://api.stopforumspam.org/api
	ripestatRIRURL   string // default https://stat.ripe.net/data/rir-stats-country/data.json
}

func defaultMultiDBEndpoints() multiDBEndpoints {
	return multiDBEndpoints{
		scamalyticsURL:   "https://scamalytics.com/ip/",
		ipinfoWidgetURL:  "https://ipinfo.io/widget/demo/",
		ip2locationURL:   "https://api.ip2location.io/",
		peeringdbNetURL:  "https://www.peeringdb.com/api/net",
		sansISCURL:       "https://isc.sans.edu/api/ip/",
		stopForumSpamURL: "https://api.stopforumspam.org/api",
		ripestatRIRURL:   "https://stat.ripe.net/data/rir-stats-country/data.json",
	}
}

func queryBuiltinMultiDB(ctx context.Context, ip string, asn int64, basic *IPBasicInfo, flags riskFlags, ipapiis *IPAPIISInfo, dnsblListed []string) *IPMultiDBEvidence {
	return queryMultiDBWithClient(ctx, netx.NewHTTPClient(multiDBQueryTimeout), defaultMultiDBEndpoints(), ip, asn, basic, flags, ipapiis, dnsblListed)
}

func queryMultiDBWithClient(
	ctx context.Context,
	client *http.Client,
	ep multiDBEndpoints,
	ip string,
	asn int64,
	basic *IPBasicInfo,
	flags riskFlags,
	ipapiis *IPAPIISInfo,
	dnsblListed []string,
) *IPMultiDBEvidence {
	if client == nil {
		client = netx.NewHTTPClient(multiDBQueryTimeout)
	}
	var (
		scamRes       IPDatabaseAssessment
		scamLists     []string
		scamOrg       string
		ipinfoRes     IPDatabaseAssessment
		ipinfoComp    string
		ipinfoASN     string
		ipinfoAnycast bool
		rirCountry    string
		ip2locRes     IPDatabaseAssessment
		pdbRes        IPDatabaseAssessment
		pdbName       string
		sansRes       IPDatabaseAssessment
		sfsRes        IPDatabaseAssessment
		wg            sync.WaitGroup
	)

	wg.Add(7)
	go func() {
		defer wg.Done()
		scamRes, scamLists, scamOrg = fetchScamalyticsAssessment(ctx, client, ep.scamalyticsURL, ip)
	}()
	go func() {
		defer wg.Done()
		ipinfoRes, ipinfoASN, ipinfoComp, ipinfoAnycast = fetchIPInfoWidgetAssessment(ctx, client, ep.ipinfoWidgetURL, ip)
	}()
	go func() {
		defer wg.Done()
		rirCountry = fetchRIPEstatRIRCountry(ctx, client, ep.ripestatRIRURL, ip)
	}()
	go func() {
		defer wg.Done()
		ip2locRes = fetchIP2LocationAssessment(ctx, client, ep.ip2locationURL, ip)
	}()
	go func() {
		defer wg.Done()
		pdbRes, pdbName = fetchPeeringDBAssessment(ctx, client, ep.peeringdbNetURL, asn)
	}()
	go func() {
		defer wg.Done()
		sansRes = fetchSANSISCAssessment(ctx, client, ep.sansISCURL, ip)
	}()
	go func() {
		defer wg.Done()
		sfsRes = fetchStopForumSpamAssessment(ctx, client, ep.stopForumSpamURL, ip)
	}()
	wg.Wait()

	// Build primary ip-api assessment row from already-fetched primary metadata.
	ipAPIRow := buildIPAPIAssessment(basic, flags)

	databases := []IPDatabaseAssessment{
		scamRes,
		ipinfoRes,
		ip2locRes,
		ipAPIRow,
		pdbRes,
		sansRes,
		sfsRes,
	}

	usage := synthesizeUsageClassification(basic, flags, ipapiis, ipinfoRes, ipinfoASN, ipinfoComp, pdbRes, pdbName, scamRes, scamOrg)
	factors := aggregateRiskFactors(databases, dnsblListed, scamLists)

	return &IPMultiDBEvidence{
		Usage:       usage,
		Databases:   databases,
		RiskFactors: factors,
		RIRCountry:  rirCountry,
		IsAnycast:   ipinfoAnycast,
	}
}

func boolPtr(v bool) *bool { return &v }

func normalizeUsageCategory(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "isp", "cable/dsl/isp", "nsp", "fixed line isp", "line isp", "residential":
		return IPUsageISP
	case "hosting", "content", "datacenter", "data center", "dch", "cdn", "route server", "network services":
		return IPUsageHosting
	case "business", "enterprise", "commercial", "com", "corporate":
		return IPUsageBusiness
	case "education", "educational/research", "edu", "academic":
		return IPUsageEducation
	case "government", "gov", "non-profit", "military":
		return IPUsageGovernment
	case "mobile", "mob", "cellular":
		return IPUsageMobile
	default:
		return ""
	}
}

func inferOrgUsageHeuristic(name string, hostingHint, mobileHint bool) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if mobileHint {
		return IPUsageMobile
	}
	hostingKeywords := []string{
		"cloud", "hosting", "datacenter", "data center", "vps", "server", "linode", "vultr",
		"digitalocean", "hetzner", "ovh", "leaseweb", "choopa", "constant company", "akamai",
		"cloudflare", "amazon", "aws", "google llc", "microsoft", "oracle", "alibaba", "tencent",
		"contabo", "racknerd", "dmit", "bandwagon", "it7", "misaka", "nearoute", "zenlayer",
		"cogent", "hurricane electric", "colocation", "idc",
	}
	for _, kw := range hostingKeywords {
		if strings.Contains(lower, kw) {
			return IPUsageHosting
		}
	}
	ispKeywords := []string{
		"telecom", "communications", "broadband", "unicom", "chinanet", "cmnet", "mobile",
		"comcast", "verizon", "at&t", "charter", "spectrum", "cox", "centurylink", "deutsche telekom",
		"orange", "vodafone", "bt ", "virgin media", "ntt ", "kddi", "softbank", "hinet",
		"chunghwa", "hkt", "pccw", "singtel", "starhub", "kt corp", "sk broadband",
	}
	for _, kw := range ispKeywords {
		if strings.Contains(lower, kw) {
			return IPUsageISP
		}
	}
	if hostingHint {
		return IPUsageHosting
	}
	if lower != "" {
		return IPUsageBusiness
	}
	return IPUsageUnknown
}

func synthesizeUsageClassification(
	basic *IPBasicInfo,
	flags riskFlags,
	ipapiis *IPAPIISInfo,
	ipinfoRow IPDatabaseAssessment,
	ipinfoASNName, ipinfoCompName string,
	pdbRow IPDatabaseAssessment,
	pdbName string,
	scamRow IPDatabaseAssessment,
	scamOrg string,
) *IPUsageClassification {
	u := &IPUsageClassification{
		ASNType:     IPUsageUnknown,
		CompanyType: IPUsageUnknown,
	}
	if basic != nil {
		u.ASNName = firstNonEmpty(ipinfoASNName, pdbName, basic.ISP, basic.Org)
		u.CompanyName = firstNonEmpty(ipinfoCompName, scamOrg, basic.Org, basic.ISP)
	}
	if ipapiis != nil && ipapiis.Supported {
		if u.CompanyName == "" && ipapiis.Company != "" {
			u.CompanyName = ipapiis.Company
		}
	}

	// 1. ASN Type priority: IPinfo asn.type > PeeringDB info_type > heuristic from primary ISP/ASN
	switch {
	case ipinfoRow.Status == "ok" && ipinfoRow.ASNType != "":
		u.ASNType = ipinfoRow.ASNType
		u.ASNTypeSource = "IPinfo"
		if pdbRow.Status == "ok" && pdbRow.ASNType == u.ASNType {
			u.ASNTypeSource = "IPinfo+PeeringDB"
		}
	case pdbRow.Status == "ok" && pdbRow.ASNType != "":
		u.ASNType = pdbRow.ASNType
		u.ASNTypeSource = "PeeringDB"
	case basic != nil:
		u.ASNType = inferOrgUsageHeuristic(firstNonEmpty(basic.ISP, u.ASNName), flags.hosting, false)
		if u.ASNType != IPUsageUnknown {
			u.ASNTypeSource = "ip-api"
		}
	}

	// 2. Company Type priority: IPinfo company.type > Scamalytics datacenter/org > heuristic on Org/Company
	switch {
	case ipinfoRow.Status == "ok" && ipinfoRow.CompanyType != "":
		u.CompanyType = ipinfoRow.CompanyType
		u.CompanyTypeSource = "IPinfo"
	case scamRow.Status == "ok" && scamRow.Hosting != nil && *scamRow.Hosting:
		u.CompanyType = IPUsageHosting
		u.CompanyTypeSource = "Scamalytics"
	case basic != nil || (ipapiis != nil && ipapiis.Supported):
		compName := u.CompanyName
		if ipapiis != nil && ipapiis.Company != "" {
			compName = ipapiis.Company
		}
		u.CompanyType = inferOrgUsageHeuristic(compName, flags.hosting, false)
		if u.CompanyType != IPUsageUnknown {
			u.CompanyTypeSource = "ip-api"
		}
	}

	switch {
	case u.ASNType == IPUsageUnknown || u.CompanyType == IPUsageUnknown:
		u.Consistent = false
		u.MatchStatus = "partial"
	case u.ASNType == u.CompanyType:
		u.Consistent = true
		u.MatchStatus = "consistent"
	default:
		u.Consistent = false
		u.MatchStatus = "mismatch"
	}
	return u
}

func aggregateRiskFactors(dbs []IPDatabaseAssessment, dnsblListed, scamLists []string) *IPRiskFactors {
	rf := &IPRiskFactors{}
	for _, db := range dbs {
		if db.Status != "ok" {
			continue
		}
		if db.Proxy != nil && *db.Proxy {
			rf.Proxy = append(rf.Proxy, db.Database)
		}
		if db.VPN != nil && *db.VPN {
			rf.VPN = append(rf.VPN, db.Database)
		}
		if db.Tor != nil && *db.Tor {
			rf.Tor = append(rf.Tor, db.Database)
		}
		if db.Hosting != nil && *db.Hosting {
			rf.Hosting = append(rf.Hosting, db.Database)
		}
		if db.Relay != nil && *db.Relay {
			rf.Relay = append(rf.Relay, db.Database)
		}
		if db.Abuser != nil && *db.Abuser {
			rf.Abuser = append(rf.Abuser, db.Database)
		}
	}
	seenLists := map[string]struct{}{}
	for _, z := range dnsblListed {
		z = strings.TrimSpace(z)
		if z != "" {
			seenLists[z] = struct{}{}
		}
	}
	for _, z := range scamLists {
		z = strings.TrimSpace(z)
		if z != "" {
			seenLists["scamalytics:"+z] = struct{}{}
		}
	}
	if len(seenLists) > 0 {
		rf.ExternalBlacklists = make([]string, 0, len(seenLists))
		for z := range seenLists {
			rf.ExternalBlacklists = append(rf.ExternalBlacklists, z)
		}
		sort.Strings(rf.ExternalBlacklists)
	}
	return rf
}

func buildIPAPIAssessment(basic *IPBasicInfo, flags riskFlags) IPDatabaseAssessment {
	row := IPDatabaseAssessment{
		Database: "ip-api",
		Status:   "unavailable",
	}
	if basic == nil || basic.Error != "" {
		return row
	}
	row.Status = "ok"
	row.CountryCode = basic.CountryCode
	row.Proxy = boolPtr(flags.proxy)
	row.Hosting = boolPtr(flags.hosting)
	row.ASNType = inferOrgUsageHeuristic(basic.ISP, flags.hosting, false)
	row.CompanyType = inferOrgUsageHeuristic(firstNonEmpty(basic.Org, basic.ISP), flags.hosting, false)
	switch {
	case flags.proxy:
		row.Score = "proxy"
		row.RiskLevel = "medium"
	case flags.hosting:
		row.Score = "datacenter"
		row.RiskLevel = "low"
	default:
		row.Score = "clean"
		row.RiskLevel = "low"
	}
	return row
}

// --- 1. Scamalytics parser ---

var (
	scamPreRE   = regexp.MustCompile(`(?is)<pre[^>]*>(.*?)</pre>`)
	scamScoreRE = regexp.MustCompile(`(?i)"score"\s*:\s*"(\d+)"`)
	scamRiskRE  = regexp.MustCompile(`(?i)"risk"\s*:\s*"([a-z _-]+)"`)
	scamRowRE   = regexp.MustCompile(`(?is)<th[^>]*>(.*?)</th>\s*<td[^>]*>\s*(?:<div[^>]*>(.*?)</div>|(.*?))\s*</td>`)
	htmlTagRE   = regexp.MustCompile(`<[^>]+>`)
)

func cleanHTMLText(s string) string {
	stripped := htmlTagRE.ReplaceAllString(s, " ")
	unescaped := html.UnescapeString(stripped)
	return strings.Join(strings.Fields(unescaped), " ")
}

func fetchScamalyticsAssessment(ctx context.Context, client *http.Client, baseURL, ip string) (IPDatabaseAssessment, []string, string) {
	row := IPDatabaseAssessment{Database: "Scamalytics", Status: "unavailable"}
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(baseURL) == "" {
		return row, nil, ""
	}
	qCtx, cancel := context.WithTimeout(ctx, multiDBQueryTimeout)
	defer cancel()

	endpoint := strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(strings.TrimSpace(ip))
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		row.Message = err.Error()
		return row, nil, ""
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := client.Do(req)
	if err != nil {
		row.Message = err.Error()
		return row, nil, ""
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		row.Status = "rate_limited"
		row.Message = "HTTP 429"
		return row, nil, ""
	}
	if resp.StatusCode != http.StatusOK {
		row.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return row, nil, ""
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, multiDBMaxBodyBytes))
	if err != nil {
		row.Message = err.Error()
		return row, nil, ""
	}
	return parseScamalyticsHTML(string(bodyBytes))
}

func parseScamalyticsHTML(body string) (IPDatabaseAssessment, []string, string) {
	row := IPDatabaseAssessment{Database: "Scamalytics", Status: "unavailable"}
	scoreStr := ""
	riskStr := ""
	if preMatch := scamPreRE.FindStringSubmatch(body); len(preMatch) == 2 {
		pre := preMatch[1]
		if m := scamScoreRE.FindStringSubmatch(pre); len(m) == 2 {
			scoreStr = m[1]
		}
		if m := scamRiskRE.FindStringSubmatch(pre); len(m) == 2 {
			riskStr = strings.ToLower(strings.TrimSpace(m[1]))
		}
	}
	if scoreStr == "" {
		if m := scamScoreRE.FindStringSubmatch(body); len(m) == 2 {
			scoreStr = m[1]
		}
		if m := scamRiskRE.FindStringSubmatch(body); len(m) == 2 {
			riskStr = strings.ToLower(strings.TrimSpace(m[1]))
		}
	}
	if scoreStr == "" {
		row.Message = "fraud score block not found"
		return row, nil, ""
	}

	row.Status = "ok"
	if riskStr != "" {
		row.Score = fmt.Sprintf("%s/100 (%s)", scoreStr, riskStr)
		row.RiskLevel = strings.ReplaceAll(riskStr, " ", "_")
	} else {
		row.Score = scoreStr + "/100"
	}
	if n, err := strconv.Atoi(scoreStr); err == nil && n >= 50 {
		row.Abuser = boolPtr(true)
	}

	var listed []string
	var orgName string
	knownLists := map[string]string{
		"firehol":        "Firehol",
		"ip2proxylite":   "IP2ProxyLite",
		"ipsum":          "IPsum",
		"spamhaus":       "Spamhaus",
		"x4bnet spambot": "X4Bnet",
	}

	for _, match := range scamRowRE.FindAllStringSubmatch(body, -1) {
		key := strings.ToLower(cleanHTMLText(match[1]))
		valRaw := firstNonEmpty(match[2], match[3])
		val := cleanHTMLText(valRaw)
		valLower := strings.ToLower(val)
		isYes := valLower == "yes"
		isNo := valLower == "no"

		switch key {
		case "country code":
			if len(val) == 2 {
				row.CountryCode = strings.ToUpper(val)
			}
		case "organization name":
			if val != "" && !strings.EqualFold(val, "n/a") {
				orgName = val
			}
		case "datacenter", "server":
			if isYes {
				row.Hosting = boolPtr(true)
				row.CompanyType = IPUsageHosting
			} else if isNo && row.Hosting == nil {
				row.Hosting = boolPtr(false)
			}
		case "anonymizing vpn", "vpn":
			if isYes {
				row.VPN = boolPtr(true)
			} else if isNo && row.VPN == nil {
				row.VPN = boolPtr(false)
			}
		case "tor exit node":
			if isYes {
				row.Tor = boolPtr(true)
			} else if isNo {
				row.Tor = boolPtr(false)
			}
		case "public proxy", "web proxy":
			if isYes {
				row.Proxy = boolPtr(true)
			} else if isNo && row.Proxy == nil {
				row.Proxy = boolPtr(false)
			}
		case "apple icloud private relay":
			if isYes {
				row.Relay = boolPtr(true)
			} else if isNo && row.Relay == nil {
				row.Relay = boolPtr(false)
			}
		default:
			if canonical, ok := knownLists[key]; ok && isYes {
				listed = append(listed, canonical)
				row.Abuser = boolPtr(true)
			}
		}
	}
	return row, listed, orgName
}

// --- 2. IPinfo widget demo parser ---

type ipinfoWidgetEnvelope struct {
	Data struct {
		Country string `json:"country"`
		ASN     struct {
			ASN  string `json:"asn"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"asn"`
		Company struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"company"`
		Privacy struct {
			VPN     bool `json:"vpn"`
			Proxy   bool `json:"proxy"`
			Tor     bool `json:"tor"`
			Relay   bool `json:"relay"`
			Hosting bool `json:"hosting"`
		} `json:"privacy"`
		IsAnycast   bool `json:"is_anycast"`
		IsMobile    bool `json:"is_mobile"`
		IsAnonymous bool `json:"is_anonymous"`
		IsHosting   bool `json:"is_hosting"`
	} `json:"data"`
}

func fetchIPInfoWidgetAssessment(ctx context.Context, client *http.Client, baseURL, ip string) (IPDatabaseAssessment, string, string, bool) {
	row := IPDatabaseAssessment{Database: "IPinfo", Status: "unavailable"}
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(baseURL) == "" {
		return row, "", "", false
	}
	qCtx, cancel := context.WithTimeout(ctx, multiDBQueryTimeout)
	defer cancel()

	endpoint := strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(strings.TrimSpace(ip))
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		row.Message = err.Error()
		return row, "", "", false
	}
	// ipinfo widget rejects desktop browser UA + Accept: application/json with HTTP 406.
	req.Header.Set("User-Agent", "curl/8.5.0")
	req.Header.Set("Referer", "https://ipinfo.io/")

	resp, err := client.Do(req)
	if err != nil {
		row.Message = err.Error()
		return row, "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		row.Status = "rate_limited"
		row.Message = "HTTP 429"
		return row, "", "", false
	}
	if resp.StatusCode != http.StatusOK {
		row.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return row, "", "", false
	}

	var env ipinfoWidgetEnvelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, multiDBMaxBodyBytes)).Decode(&env); err != nil {
		row.Message = err.Error()
		return row, "", "", false
	}
	d := env.Data
	if d.Country == "" && d.ASN.ASN == "" && d.Company.Name == "" {
		row.Message = "empty widget payload"
		return row, "", "", false
	}

	row.Status = "ok"
	row.CountryCode = strings.ToUpper(strings.TrimSpace(d.Country))
	row.ASNType = normalizeUsageCategory(d.ASN.Type)
	row.CompanyType = normalizeUsageCategory(d.Company.Type)
	if d.IsMobile && row.ASNType == "" {
		row.ASNType = IPUsageMobile
	}
	hosting := d.Privacy.Hosting || d.IsHosting || row.CompanyType == IPUsageHosting
	row.VPN = boolPtr(d.Privacy.VPN)
	row.Proxy = boolPtr(d.Privacy.Proxy)
	row.Tor = boolPtr(d.Privacy.Tor)
	row.Relay = boolPtr(d.Privacy.Relay)
	row.Hosting = boolPtr(hosting)

	switch {
	case d.Privacy.Tor || d.Privacy.Proxy || d.Privacy.VPN || d.IsAnonymous:
		row.Score = "anonymous"
		row.RiskLevel = "medium"
	case hosting:
		row.Score = "hosting"
		row.RiskLevel = "low"
	default:
		row.Score = "clean"
		row.RiskLevel = "low"
	}
	return row, strings.TrimSpace(d.ASN.Name), strings.TrimSpace(d.Company.Name), d.IsAnycast
}

// --- 3. IP2Location keyless API parser ---

type ip2locationResponse struct {
	CountryCode string `json:"country_code"`
	ASN         string `json:"asn"`
	AS          string `json:"as"`
	IsProxy     *bool  `json:"is_proxy"`
}

func fetchIP2LocationAssessment(ctx context.Context, client *http.Client, baseURL, ip string) IPDatabaseAssessment {
	row := IPDatabaseAssessment{Database: "IP2Location", Status: "unavailable"}
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(baseURL) == "" {
		return row
	}
	qCtx, cancel := context.WithTimeout(ctx, multiDBQueryTimeout)
	defer cancel()

	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	endpoint := strings.TrimRight(baseURL, "/") + sep + "ip=" + url.QueryEscape(strings.TrimSpace(ip))
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		row.Message = err.Error()
		return row
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		row.Message = err.Error()
		return row
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		row.Status = "rate_limited"
		row.Message = "HTTP 429"
		return row
	}
	if resp.StatusCode != http.StatusOK {
		row.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return row
	}

	var parsed ip2locationResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&parsed); err != nil {
		row.Message = err.Error()
		return row
	}
	if parsed.CountryCode == "" && parsed.IsProxy == nil {
		row.Message = "empty ip2location payload"
		return row
	}
	row.Status = "ok"
	row.CountryCode = strings.ToUpper(strings.TrimSpace(parsed.CountryCode))
	if parsed.AS != "" {
		row.ASNType = inferOrgUsageHeuristic(parsed.AS, false, false)
	}
	if parsed.IsProxy != nil {
		row.Proxy = parsed.IsProxy
		if *parsed.IsProxy {
			row.Score = "proxy"
			row.RiskLevel = "medium"
		} else {
			row.Score = "clean"
			row.RiskLevel = "low"
		}
	} else {
		row.Score = "clean"
		row.RiskLevel = "low"
	}
	return row
}

// --- 4. PeeringDB BGP network classification ---

type peeringDBNetResponse struct {
	Data []struct {
		Name     string `json:"name"`
		InfoType string `json:"info_type"`
	} `json:"data"`
}

func fetchPeeringDBAssessment(ctx context.Context, client *http.Client, baseURL string, asn int64) (IPDatabaseAssessment, string) {
	row := IPDatabaseAssessment{Database: "PeeringDB", Status: "unavailable"}
	if asn <= 0 || strings.TrimSpace(baseURL) == "" {
		row.Message = "no ASN"
		return row, ""
	}
	qCtx, cancel := context.WithTimeout(ctx, multiDBQueryTimeout)
	defer cancel()

	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	endpoint := strings.TrimRight(baseURL, "/") + sep + "asn=" + strconv.FormatInt(asn, 10)
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		row.Message = err.Error()
		return row, ""
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		row.Message = err.Error()
		return row, ""
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		row.Status = "rate_limited"
		row.Message = "HTTP 429"
		return row, ""
	}
	if resp.StatusCode == http.StatusNotFound {
		row.Status = "not_listed"
		row.Score = "not listed"
		return row, ""
	}
	if resp.StatusCode != http.StatusOK {
		row.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return row, ""
	}

	var parsed peeringDBNetResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&parsed); err != nil {
		row.Message = err.Error()
		return row, ""
	}
	if len(parsed.Data) == 0 {
		row.Status = "not_listed"
		row.Score = "not listed"
		return row, ""
	}
	netEntry := parsed.Data[0]
	row.Status = "ok"
	row.ASNType = normalizeUsageCategory(netEntry.InfoType)
	if row.ASNType == "" {
		row.ASNType = inferOrgUsageHeuristic(netEntry.Name, false, false)
	}
	row.Score = firstNonEmpty(strings.TrimSpace(netEntry.InfoType), row.ASNType)
	if row.ASNType == IPUsageHosting {
		row.Hosting = boolPtr(true)
	}
	return row, strings.TrimSpace(netEntry.Name)
}

// --- 5. SANS Internet Storm Center (ISC) DShield threat feed ---

type sansISCResponse struct {
	IP struct {
		Count     *int64 `json:"count"`
		Attacks   *int64 `json:"attacks"`
		MaxRisk   *int   `json:"maxrisk"`
		ASCountry string `json:"ascountry"`
	} `json:"ip"`
}

func fetchSANSISCAssessment(ctx context.Context, client *http.Client, baseURL, ip string) IPDatabaseAssessment {
	row := IPDatabaseAssessment{Database: "SANS ISC", Status: "unavailable"}
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(baseURL) == "" {
		return row
	}
	qCtx, cancel := context.WithTimeout(ctx, multiDBQueryTimeout)
	defer cancel()

	endpoint := strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(strings.TrimSpace(ip)) + "?json"
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		row.Message = err.Error()
		return row
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		row.Message = err.Error()
		return row
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		row.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return row
	}

	var parsed sansISCResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&parsed); err != nil {
		row.Message = err.Error()
		return row
	}
	row.Status = "ok"
	row.CountryCode = normalizeCountryISO(parsed.IP.ASCountry)
	var attacks int64
	if parsed.IP.Attacks != nil {
		attacks = *parsed.IP.Attacks
	} else if parsed.IP.Count != nil {
		attacks = *parsed.IP.Count
	}
	abuser := attacks > 0 || (parsed.IP.MaxRisk != nil && *parsed.IP.MaxRisk >= 5)
	row.Abuser = boolPtr(abuser)
	if attacks > 0 {
		row.Score = fmt.Sprintf("%d attacks", attacks)
		row.RiskLevel = "medium"
		if attacks >= 50 {
			row.RiskLevel = "high"
		}
	} else {
		row.Score = "0 attacks"
		row.RiskLevel = "low"
	}
	return row
}

// --- 6. StopForumSpam public abuse lookup ---

type stopForumSpamResponse struct {
	Success int `json:"success"`
	IP      struct {
		Frequency int    `json:"frequency"`
		Appears   int    `json:"appears"`
		Country   string `json:"country"`
	} `json:"ip"`
}

func fetchStopForumSpamAssessment(ctx context.Context, client *http.Client, baseURL, ip string) IPDatabaseAssessment {
	row := IPDatabaseAssessment{Database: "StopForumSpam", Status: "unavailable"}
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(baseURL) == "" {
		return row
	}
	qCtx, cancel := context.WithTimeout(ctx, multiDBQueryTimeout)
	defer cancel()

	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	endpoint := strings.TrimRight(baseURL, "/") + sep + "ip=" + url.QueryEscape(strings.TrimSpace(ip)) + "&json"
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		row.Message = err.Error()
		return row
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		row.Message = err.Error()
		return row
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		row.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return row
	}

	var parsed stopForumSpamResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&parsed); err != nil || parsed.Success != 1 {
		row.Message = "invalid response"
		return row
	}
	row.Status = "ok"
	row.CountryCode = strings.ToUpper(strings.TrimSpace(parsed.IP.Country))
	abuser := parsed.IP.Appears > 0 || parsed.IP.Frequency > 0
	row.Abuser = boolPtr(abuser)
	if abuser {
		row.Score = fmt.Sprintf("listed (%dx)", parsed.IP.Frequency)
		row.RiskLevel = "high"
	} else {
		row.Score = "clean"
		row.RiskLevel = "low"
	}
	return row
}

type ripestatRIRCountryResponse struct {
	Data struct {
		LocatedResources []struct {
			Location string `json:"location"`
		} `json:"located_resources"`
	} `json:"data"`
}

func fetchRIPEstatRIRCountry(ctx context.Context, client *http.Client, baseURL, ip string) string {
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(baseURL) == "" {
		return ""
	}
	qCtx, cancel := context.WithTimeout(ctx, multiDBQueryTimeout)
	defer cancel()

	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	endpoint := strings.TrimRight(baseURL, "/") + sep + "resource=" + url.QueryEscape(strings.TrimSpace(ip))
	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", ua)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var parsed ripestatRIRCountryResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&parsed); err != nil {
		return ""
	}
	for _, item := range parsed.Data.LocatedResources {
		if c := normalizeCountryISO(item.Location); c != "" {
			return c
		}
	}
	return ""
}
