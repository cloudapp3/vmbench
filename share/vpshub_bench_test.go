package share

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestVPSHubBenchLiveSessionAndReceiptUpload(t *testing.T) {
	if DefaultBenchHubEndpoint != "https://vpshub.bestcheapvps.org/api/bench/report" {
		t.Fatalf("DefaultBenchHubEndpoint = %q", DefaultBenchHubEndpoint)
	}
	initURL, err := ResolveBenchHubInitURL(DefaultBenchHubEndpoint)
	if err != nil || initURL != "https://vpshub.bestcheapvps.org/api/bench/init" {
		t.Fatalf("ResolveBenchHubInitURL = %q, %v", initURL, err)
	}

	var gotInitPreset string
	var gotSessionHdr, gotTagHdr, gotContentType string

	srv, client := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bench/init":
			var body struct {
				Preset   string   `json:"preset"`
				Sections []string `json:"sections"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotInitPreset = body.Preset
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true,"session_token":"nonce123.1700000.12000.sig456","min_elapsed_ms":12000}`)
		case "/api/bench/report":
			gotSessionHdr = r.Header.Get("X-VMBench-Session")
			gotTagHdr = r.Header.Get("X-VMBench-Tag")
			gotContentType = r.Header.Get("Content-Type")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{
				"ok": true,
				"id": "a1b2c3d4e5",
				"url": "https://vpshub.bestcheapvps.org/b/a1b2c3d4e5",
				"zh_url": "https://vpshub.bestcheapvps.org/zh/b/a1b2c3d4e5",
				"image_url": "https://vpshub.bestcheapvps.org/b/a1b2c3d4e5.png",
				"dark_image_url": "https://vpshub.bestcheapvps.org/b/a1b2c3d4e5.png?theme=dark",
				"svg_url": "https://vpshub.bestcheapvps.org/b/a1b2c3d4e5.svg",
				"verify_tier": "live_verified"
			}`)
		default:
			http.NotFound(w, r)
		}
	})

	reportEP := srv.URL + "/api/bench/report"
	tok, err := StartLiveSession(context.Background(), SessionInitOptions{
		Preset:         "full",
		Sections:       []string{"hardware", "ip_quality", "route"},
		ReportEndpoint: reportEP,
		UserAgent:      "vmbench/test",
		Client:         client,
	})
	if err != nil {
		t.Fatalf("StartLiveSession error: %v", err)
	}
	if tok != "nonce123.1700000.12000.sig456" || gotInitPreset != "full" {
		t.Fatalf("unexpected session init: tok=%q preset=%q", tok, gotInitPreset)
	}

	receipt, attempts, err := UploadWithReceipt(context.Background(), []byte(`{"report_kind":"checkup"}`), UploadOptions{
		Providers:    []string{ProviderBenchHub},
		Client:       client,
		Endpoints:    map[string]string{ProviderBenchHub: reportEP},
		SessionToken: tok,
		Tag:          "DMIT LAX.Pro.MALIBU",
	})
	if err != nil || len(attempts) != 0 {
		t.Fatalf("UploadWithReceipt failed: %v (attempts=%v)", err, attempts)
	}
	if !strings.Contains(gotContentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotSessionHdr != tok {
		t.Errorf("X-VMBench-Session = %q, want %q", gotSessionHdr, tok)
	}
	if gotTagHdr != "DMIT LAX.Pro.MALIBU" {
		t.Errorf("X-VMBench-Tag = %q", gotTagHdr)
	}
	if receipt.VerifyTier != "live_verified" || receipt.ImageURL != "https://vpshub.bestcheapvps.org/b/a1b2c3d4e5.png" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}

	snippets := BuildForumSnippets(receipt, true)
	if !strings.Contains(snippets.NodeSeekMarkdown, "https://vpshub.bestcheapvps.org/zh/b/a1b2c3d4e5") {
		t.Errorf("NodeSeekMarkdown = %q", snippets.NodeSeekMarkdown)
	}
	if snippets.HostLocBBCode != "[url=https://vpshub.bestcheapvps.org/zh/b/a1b2c3d4e5][img]https://vpshub.bestcheapvps.org/b/a1b2c3d4e5.png[/img][/url]" {
		t.Errorf("HostLocBBCode = %q", snippets.HostLocBBCode)
	}

	var box bytes.Buffer
	WriteShareBox(&box, receipt, true, true)
	rendered := box.String()
	for _, want := range []string{"LIVE VERIFIED", "NodeSeek", "HostLoc", "OSC 52"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("WriteShareBox missing %q:\n%s", want, rendered)
		}
	}

	if seq := EncodeOSC52("hello", false); seq != "\x1b]52;c;aGVsbG8=\x07" {
		t.Errorf("EncodeOSC52 plain = %q", seq)
	}
	if seq := EncodeOSC52("hello", true); !strings.HasPrefix(seq, "\x1bPtmux;") {
		t.Errorf("EncodeOSC52 tmux = %q", seq)
	}
}

func TestMarkdownRendersVerdictTableAndDetailsFold(t *testing.T) {
	rep := checkup.CheckupReport{
		ReportKind: "checkup",
		Status:     "ok",
		System: sysinfo.SystemInfo{
			CPU:            sysinfo.CPUInfo{Model: "AMD EPYC 9654", LogicalCores: 2},
			Memory:         sysinfo.MemoryInfo{TotalBytes: 2 * 1024 * 1024 * 1024},
			OS:             sysinfo.OSInfo{Name: "Debian 13"},
			Virtualization: sysinfo.VirtualizationInfo{System: "kvm"},
			Platform:       sysinfo.PlatformDiagnostics{VirtioBalloon: "absent", KSM: "disabled"},
		},
		Hardware: checkup.HardwareSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok"},
		},
	}
	var buf bytes.Buffer
	if err := checkup.WriteMarkdown(&buf, rep); err != nil {
		t.Fatal(err)
	}
	md := buf.String()
	if !strings.Contains(md, "| :--- | :--- |") {
		t.Fatalf("expected top Markdown verdict table:\n%s", md)
	}
	if !strings.Contains(md, "<details>") || !strings.Contains(md, "</details>") {
		t.Fatalf("expected collapsible <details> section wrapper:\n%s", md)
	}
}
