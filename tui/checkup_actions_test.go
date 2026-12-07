package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/share"
	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestConfigQuickKeysCyclePresetAndToggleChinaISP(t *testing.T) {
	m := scrollTestModel(t, pageConfig, nil)

	// Press 'p' to cycle full -> quick
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	um := updated.(Model)
	if um.config.preset != "quick" {
		t.Fatalf("preset after 'p' = %q, want quick", um.config.preset)
	}
	if um.config.sections.Route || !um.config.sections.Speed {
		t.Fatalf("quick preset sections mismatch: %+v", um.config.sections)
	}

	// Press 'c' to enable China ISP speed alongside Cloudflare
	updated, _ = um.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	um = updated.(Model)
	providers := um.config.speedProviders()
	if strings.Join(providers, ",") != "cloudflare,china_isp" {
		t.Fatalf("speedProviders after 'c' = %v, want cloudflare,china_isp", providers)
	}

	// Press 'g' to toggle Global Interconnect on top of Cloudflare + China ISP
	updated, _ = um.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	um = updated.(Model)
	if got := strings.Join(um.config.speedProviders(), ","); got != "cloudflare,china_isp,global" {
		t.Fatalf("speedProviders after 'g' = %q, want cloudflare,china_isp,global", got)
	}

	// Press 'd' to cycle ping scope core -> provinces -> all
	updated, _ = um.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	um = updated.(Model)
	if got := um.config.pingScopeValue(); got != checkup.PingScopeProvinces {
		t.Fatalf("pingScope after 'd' = %q, want provinces", got)
	}
}

func TestCheckupResultsSaveMarkdownAndExplicitShare(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmpDir := t.TempDir()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "https://bench.bestcheapvps.org/r/deadbeef1234\n")
	}))
	defer srv.Close()

	origClient := tuiShareUploadClient
	origProviders := share.DefaultProviders
	tuiShareUploadClient = srv.Client()
	t.Setenv(share.EnvBenchHubURL, srv.URL+"/api/v1/share")
	t.Cleanup(func() {
		tuiShareUploadClient = origClient
		_ = origProviders
	})

	rep := checkup.CheckupReport{
		ReportKind: "checkup",
		Status:     "ok",
		System: sysinfo.SystemInfo{
			OS:             sysinfo.OSInfo{Hostname: "tui-node", Name: "Debian 13"},
			Virtualization: sysinfo.VirtualizationInfo{System: "kvm"},
		},
		NetworkInfo: checkup.NetworkInfoSection{
			SectionState: checkup.SectionState{Enabled: true, Status: "ok"},
			Result: &checkup.NetworkIdentityResult{
				PublicIPv4: &checkup.PublicIPIdentity{IP: "91.198.174.192", IPVersion: "v4"},
			},
		},
	}

	m := NewModel("", "")
	m.width = 100
	m.height = 45
	m.page = pageCheckupResults
	m.checkupReport = &rep

	// 1. Export Markdown ('m')
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	if cmd == nil {
		t.Fatal("expected markdown save cmd on 'm'")
	}
	saveMsg := cmd()
	updated, _ = updated.Update(saveMsg)
	entries, _ := os.ReadDir(tmpDir)
	foundMD := false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".md") {
			foundMD = true
		}
	}
	if !foundMD {
		t.Fatalf("expected exported .md file in %s, got %v", tmpDir, entries)
	}

	// 2. Share ('u' -> confirm prompt -> 'y' -> upload)
	updated, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	um := updated.(Model)
	if !um.checkupShareConfirm {
		t.Fatal("pressing 'u' must ask for explicit confirmation first")
	}
	updated, shareCmd := um.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if shareCmd == nil {
		t.Fatal("pressing 'y' should start share upload cmd")
	}
	doneMsg := shareCmd()
	updated, _ = updated.Update(doneMsg)
	um = updated.(Model)
	if um.checkupShareURL != "https://bench.bestcheapvps.org/r/deadbeef1234" {
		t.Fatalf("unexpected share URL: %q (toast=%+v)", um.checkupShareURL, um.toast)
	}
}
