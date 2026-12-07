package netio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQueryMultiDBExtractsDualUsageMismatchAndFraudScores(t *testing.T) {
	// Simulate a classic "rented carrier ASN block used by a VPS hosting company":
	// ASN Type = ISP (from IPinfo + PeeringDB), Company Type = Hosting (from IPinfo + Scamalytics).
	mux := http.NewServeMux()
	mux.HandleFunc("/scam/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body>
		<pre>{"ip":"203.0.113.8","score":"14","risk":"low"}</pre>
		<table>
			<tr><th>Country Code</th><td><div>HK</div></td></tr>
			<tr><th>Organization Name</th><td><div>Acme Cloud VPS Ltd</div></td></tr>
			<tr><th>Datacenter</th><td><div>Yes</div></td></tr>
			<tr><th>Anonymizing VPN</th><td><div>Yes</div></td></tr>
			<tr><th>Tor Exit Node</th><td><div>No</div></td></tr>
			<tr><th>Public Proxy</th><td><div>No</div></td></tr>
			<tr><th>Firehol</th><td><div>Yes</div></td></tr>
			<tr><th>Spamhaus</th><td><div>No</div></td></tr>
		</table></body></html>`))
	})
	mux.HandleFunc("/ipinfo/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"data": {
				"country": "HK",
				"asn": {"asn": "AS4760", "name": "HKT Limited", "type": "isp"},
				"company": {"name": "Acme Cloud VPS Ltd", "type": "hosting"},
				"privacy": {"vpn": true, "proxy": false, "tor": false, "relay": false, "hosting": true},
				"is_hosting": true
			}
		}`))
	})
	mux.HandleFunc("/ip2loc", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"country_code":"HK","asn":"4760","as":"HKT Limited","is_proxy":true}`))
	})
	mux.HandleFunc("/pdb", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"name":"HKT Limited","info_type":"Cable/DSL/ISP"}]}`))
	})
	mux.HandleFunc("/sans/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ip":{"attacks":3,"maxrisk":2,"ascountry":"HK"}}`))
	})
	mux.HandleFunc("/sfs", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":1,"ip":{"frequency":0,"appears":0,"country":"hk"}}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	ep := multiDBEndpoints{
		scamalyticsURL:   srv.URL + "/scam",
		ipinfoWidgetURL:  srv.URL + "/ipinfo",
		ip2locationURL:   srv.URL + "/ip2loc",
		peeringdbNetURL:  srv.URL + "/pdb",
		sansISCURL:       srv.URL + "/sans",
		stopForumSpamURL: srv.URL + "/sfs",
	}
	basic := &IPBasicInfo{
		IP:          "203.0.113.8",
		CountryCode: "HK",
		ASN:         4760,
		ISP:         "HKT Limited",
		Org:         "Acme Cloud VPS Ltd",
		Hosting:     true,
	}

	ev := queryMultiDBWithClient(context.Background(), srv.Client(), ep, "203.0.113.8", 4760, basic, riskFlags{hosting: true}, nil, []string{"bl.spamcop.net"})
	if ev == nil || ev.Usage == nil {
		t.Fatal("expected non-nil IPMultiDBEvidence and Usage")
	}
	if ev.Usage.ASNType != IPUsageISP || ev.Usage.CompanyType != IPUsageHosting {
		t.Fatalf("Usage = %+v, want ASNType=isp & CompanyType=hosting", ev.Usage)
	}
	if ev.Usage.Consistent || ev.Usage.MatchStatus != "mismatch" {
		t.Fatalf("Usage.MatchStatus = %q (Consistent=%v), want mismatch", ev.Usage.MatchStatus, ev.Usage.Consistent)
	}
	if ev.Usage.ASNTypeSource != "IPinfo+PeeringDB" {
		t.Fatalf("ASNTypeSource = %q, want IPinfo+PeeringDB", ev.Usage.ASNTypeSource)
	}
	if len(ev.Databases) != 7 {
		t.Fatalf("len(Databases) = %d, want 7", len(ev.Databases))
	}
	if ev.Databases[0].Database != "Scamalytics" || ev.Databases[0].Score != "14/100 (low)" {
		t.Fatalf("Scamalytics assessment = %+v, want 14/100 (low)", ev.Databases[0])
	}
	if len(ev.RiskFactors.VPN) != 2 {
		t.Fatalf("RiskFactors.VPN = %v, want Scamalytics & IPinfo", ev.RiskFactors.VPN)
	}
	if len(ev.RiskFactors.Proxy) != 1 || ev.RiskFactors.Proxy[0] != "IP2Location" {
		t.Fatalf("RiskFactors.Proxy = %v, want [IP2Location]", ev.RiskFactors.Proxy)
	}
	if len(ev.RiskFactors.ExternalBlacklists) != 2 {
		t.Fatalf("ExternalBlacklists = %v, want spamcop + scamalytics:Firehol", ev.RiskFactors.ExternalBlacklists)
	}
}
