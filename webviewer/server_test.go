package webviewer

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestServerUploadRedactsAndRendersEcosystemCard(t *testing.T) {
	srv, err := NewServer(Config{
		StoreDir:      t.TempDir(),
		PublicBaseURL: "https://bench.bestcheapvps.org",
		InstallScript: []byte("#!/usr/bin/env bash\necho ok\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	rep := checkup.CheckupReport{
		ReportKind: "checkup",
		Status:     "ok",
		System: sysinfo.SystemInfo{
			OS:             sysinfo.OSInfo{Hostname: "secret-prod-node", Name: "Debian 13", Kernel: "6.12"},
			CPU:            sysinfo.CPUInfo{LogicalCores: 4},
			Memory:         sysinfo.MemoryInfo{TotalBytes: 4 * 1024 * 1024 * 1024},
			Virtualization: sysinfo.VirtualizationInfo{System: "kvm", Role: "guest"},
		},
		NetworkInfo: checkup.NetworkInfoSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok"},
			Result: &checkup.NetworkIdentityResult{
				PublicIPv4: &checkup.PublicIPIdentity{
					IP:          "89.208.245.19",
					IPVersion:   "v4",
					ASN:         25820,
					CountryCode: "US",
					Org:         "IT7 Networks",
				},
			},
		},
		Ping: checkup.PingSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok"},
			ProvinceMatrix: &netio.ProvincePingMatrix{
				CarrierAvgMs: map[string]float64{"ct": 38.2, "cm": 52.1},
			},
		},
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.Post(ts.URL+"/api/v1/share", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST status = %d: %s", resp.StatusCode, string(body))
	}
	urlBytes, _ := io.ReadAll(resp.Body)
	gotURL := strings.TrimSpace(string(urlBytes))
	if !strings.HasPrefix(gotURL, "https://bench.bestcheapvps.org/r/") {
		t.Fatalf("unexpected share URL: %q", gotURL)
	}
	id := strings.TrimPrefix(gotURL, "https://bench.bestcheapvps.org/r/")

	// Verify HTML card links to IP-VPSMarket ASN page and VPSHub, and redacts raw IP & hostname!
	cardResp, err := http.Get(ts.URL + "/r/" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer cardResp.Body.Close()
	htmlBody, _ := io.ReadAll(cardResp.Body)
	htmlStr := string(htmlBody)
	if strings.Contains(htmlStr, "89.208.245.19") || strings.Contains(htmlStr, "secret-prod-node") {
		t.Fatalf("card leaked unredacted IP or hostname:\n%s", htmlStr)
	}
	if !strings.Contains(htmlStr, "https://ip.bestcheapvps.org/asn/AS25820") {
		t.Fatalf("card missing IP-VPSMarket ASN deep link:\n%s", htmlStr)
	}
	if !strings.Contains(htmlStr, "https://vpshub.bestcheapvps.org") {
		t.Fatalf("card missing VPSHub cross-link:\n%s", htmlStr)
	}
	if !strings.Contains(htmlStr, "电信 38 ms · 移动 52 ms") || strings.Contains(htmlStr, "联通 0 ms") {
		t.Fatalf("card rendered incorrect province averages:\n%s", htmlStr)
	}

	// Verify /sh serves install script
	shResp, err := http.Get(ts.URL + "/sh")
	if err != nil {
		t.Fatal(err)
	}
	defer shResp.Body.Close()
	if shResp.StatusCode != http.StatusOK {
		t.Fatalf("/sh status = %d", shResp.StatusCode)
	}
}
