package report

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"sort"
	"strings"

	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	"github.com/cloudapp3/vmbench/sysinfo"
)

type hwHTMLTier struct {
	Has   bool
	Pct   int
	Label string
	Tone  string
}

func assessReportTier(name string, result *ResultEntry) hwHTMLTier {
	if result == nil || result.ThroughputPerSec <= 0 || result.Error != "" {
		return hwHTMLTier{}
	}
	tier, ok := termui.AssessWorkload(name, result.ThroughputPerSec, result.ThroughputUnit, i18n.Lang() == "zh-CN")
	if !ok {
		return hwHTMLTier{}
	}
	tone := "ok"
	if tier.Tone == "warn" {
		tone = "warn"
	} else if tier.Tone == "bad" {
		tone = "err"
	}
	pct := int(tier.Ratio * 100)
	if pct < 8 {
		pct = 8
	}
	if pct > 100 {
		pct = 100
	}
	return hwHTMLTier{Has: true, Pct: pct, Label: tier.Label, Tone: tone}
}

type htmlReportView struct {
	Document
	Markdown string
	ZH       bool
}

var htmlTemplate = template.Must(template.New("report").Funcs(template.FuncMap{
	"divGB":       func(value uint64) float64 { return float64(value) / (1024 * 1024 * 1024) },
	"categories":  categoriesFromDoc,
	"workloadsIn": workloadsInCategory,
	"formatTime":  formatHTMLTime,
	"formatRate":  formatHTMLThroughput,
	"formatLat":   formatHTMLLatency,
	"formatText":  formatHTMLDetail,
	"assessTier":  assessReportTier,
	"sysExtra":    sysExtraLine,
	"t":           i18n.T,
	"langTag":     i18n.LanguageTag,
}).Parse(`<!doctype html>
<html lang="{{ langTag }}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{ t "report.html.title" }}</title>
<style>
:root {
  color-scheme: light dark;
  --bg: #1e1f29; --surface: #282a36; --surface2: #343746; --line: #44475a;
  --text: #f8f8f2; --muted: #9aa5ce; --primary: #bd93f9; --accent: #8be9fd;
  --ok: #50fa7b; --okbg: rgba(80,250,123,0.14);
  --warn: #f1fa8c; --warnbg: rgba(241,250,140,0.14);
  --err: #ff5555; --errbg: rgba(255,85,85,0.16);
}
@media (prefers-color-scheme: light) {
  :root:not([data-theme]) {
    color-scheme: light;
    --bg: #f6f7fb; --surface: #ffffff; --surface2: #eef1f7; --line: #dfe3ec;
    --text: #1e2030; --muted: #5c637a; --primary: #6c4ad9; --accent: #00667a;
    --ok: #15803d; --okbg: #dcfce7;
    --warn: #a16207; --warnbg: #fef9c3;
    --err: #c61b1b; --errbg: #fee2e2;
  }
}
:root[data-theme="dark"] { color-scheme: dark; }
[data-theme="light"] {
  color-scheme: light;
  --bg: #f6f7fb; --surface: #ffffff; --surface2: #eef1f7; --line: #dfe3ec;
  --text: #1e2030; --muted: #5c637a; --primary: #6c4ad9; --accent: #00667a;
  --ok: #15803d; --okbg: #dcfce7;
  --warn: #a16207; --warnbg: #fef9c3;
  --err: #c61b1b; --errbg: #fee2e2;
}
* { box-sizing: border-box; }
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, system-ui, sans-serif; max-width: 1080px; margin: 0 auto; padding: 28px 18px 52px; color: var(--text); background: var(--bg); line-height: 1.55; font-variant-numeric: tabular-nums; }
.hero { background: var(--surface); border: 1px solid var(--line); border-radius: 12px; padding: 20px 22px; margin-bottom: 18px; }
.hero-top { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; }
.hero h1 { margin: 0; font-size: 24px; }
.hero-sub { color: var(--muted); font-size: 13.5px; margin-top: 4px; }
.btn { cursor: pointer; font: 12.5px/1.4 inherit; font-weight: 600; padding: 6px 12px; border-radius: 8px; border: 1px solid var(--line); background: var(--surface2); color: var(--text); }
.btn:hover { border-color: var(--primary); }
.sys-cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 185px), 1fr)); gap: 12px; margin-top: 16px; }
.sys-card { border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; background: var(--surface2); }
.sys-card .label { font-size: 11px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
.sys-card .value { font-weight: 650; margin: 4px 0 2px; font-size: 14px; word-break: break-word; }
.sys-card .detail { font-size: 12.5px; color: var(--muted); }
.sys-extra { color: var(--muted); font-size: 12.5px; margin: 12px 0 0; padding-top: 10px; border-top: 1px solid var(--line); }
.panel { background: var(--surface); border: 1px solid var(--line); border-radius: 12px; padding: 16px 20px; margin-bottom: 16px; }
.toolbar { display: flex; flex-wrap: wrap; gap: 8px; }
.table-wrap, #md-source { max-inline-size: 100%; overflow: auto; }
.section-title { font-size: 16px; font-weight: 650; color: var(--primary); margin: 0 0 12px; }
table { border-collapse: collapse; width: 100%; font-size: 13.5px; }
th { background: var(--surface2); color: var(--muted); font-size: 11px; text-transform: uppercase; letter-spacing: .04em; }
th, td { border-bottom: 1px solid var(--line); text-align: left; padding: 9px 10px; vertical-align: middle; }
tr:last-child td { border-bottom: 0; }
td.metric { font-weight: 600; white-space: nowrap; }
td.error { color: var(--err); }
.bar-track { width: 72px; height: 7px; background: var(--surface2); border: 1px solid var(--line); border-radius: 999px; overflow: hidden; display: inline-block; vertical-align: middle; margin-right: 6px; }
.bar-fill { display: block; height: 100%; border-radius: 999px; background: var(--ok); }
.bar-fill.warn { background: var(--warn); }
.bar-fill.err { background: var(--err); }
.badge { display: inline-block; padding: 2px 8px; border-radius: 999px; font-size: 11.5px; font-weight: 700; }
.badge.ok { color: var(--ok); background: var(--okbg); }
.badge.warn { color: var(--warn); background: var(--warnbg); }
.badge.err { color: var(--err); background: var(--errbg); }
.footer { margin-top: 24px; color: var(--muted); font-size: 12px; display: flex; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
</style>
</head>
<body>

<div class="hero">
  <div class="hero-top">
    <div>
      <h1>{{ t "report.html.title" }}</h1>
      <div class="hero-sub">{{ .System.CPU.Model }}</div>
    </div>
    <div class="toolbar">
      <button type="button" class="btn" id="copy-md-btn" data-copied="{{ if .ZH }}已复制{{ else }}Copied{{ end }}">{{ if .ZH }}复制论坛 Markdown{{ else }}Copy Forum Markdown{{ end }}</button>
      <button type="button" class="btn" id="theme-toggle-btn">{{ if .ZH }}切换明暗主题{{ else }}Toggle Theme{{ end }}</button>
    </div>
  </div>

  <div class="sys-cards">
    <div class="sys-card">
      <div class="label">{{ t "report.label.cpu" }}</div>
      <div class="value">{{ .System.CPU.Model }}</div>
      <div class="detail">{{ .System.CPU.PhysicalCores }}C / {{ .System.CPU.LogicalCores }}T</div>
    </div>
    <div class="sys-card">
      <div class="label">{{ t "report.label.memory" }}</div>
      <div class="value">{{ printf "%.1f" (divGB .System.Memory.TotalBytes) }} GB</div>
      <div class="detail">{{ .System.Memory.Type }}</div>
    </div>
    <div class="sys-card">
      <div class="label">{{ t "report.label.os" }}</div>
      <div class="value">{{ .System.OS.Name }}</div>
      <div class="detail">{{ .System.OS.Kernel }}</div>
    </div>
    <div class="sys-card">
      <div class="label">{{ t "report.label.go" }}</div>
      <div class="value">{{ .System.OS.GoVersion }}</div>
      <div class="detail">VMBench {{ .Version }}</div>
    </div>
  </div>
  {{ with sysExtra .System }}<p class="sys-extra">{{ . }}</p>{{ end }}
</div>

{{ range $cat := categories .Document }}
<div class="panel">
<h2 class="section-title" id="workload-{{ $cat }}">{{ $cat }}</h2>
<div class="table-wrap" role="region" aria-labelledby="workload-{{ $cat }}" tabindex="0"><table>
<thead><tr><th scope="col">{{ t "report.col.workload" }}</th><th scope="col">{{ t "report.col.time" }}</th><th scope="col">{{ t "report.col.throughput" }}</th><th scope="col">{{ t "report.col.latency" }}</th><th scope="col">{{ t "report.col.result" }}</th></tr></thead>
<tbody>
{{ range workloadsIn $.Results.Workloads $cat }}
<tr>
  <th scope="row">{{ .Name }}</th>
  <td class="metric">{{ formatTime .Result }}</td>
  <td class="metric">{{ formatRate .Result }}</td>
  <td class="metric">{{ formatLat .Result }}</td>
  <td class="{{ if and .Result .Result.Error }}error{{ end }}">{{ $tier := assessTier .Name .Result }}{{ if $tier.Has }}<span class="bar-track"><span class="bar-fill {{ $tier.Tone }}" style="width:{{ $tier.Pct }}%"></span></span><span class="badge {{ $tier.Tone }}">{{ $tier.Label }}</span><br>{{ end }}{{ formatText .Result }}</td>
</tr>
{{ end }}
</tbody>
</table></div>
</div>
{{ end }}

{{ if .Extensions.Workloads }}
<div class="panel">
<h2 class="section-title" id="extensions">{{ t "report.console.extensions" }}</h2>
<div class="table-wrap" role="region" aria-labelledby="extensions" tabindex="0"><table>
<thead><tr><th scope="col">{{ t "report.col.workload" }}</th><th scope="col">{{ t "report.col.category" }}</th><th scope="col">{{ t "report.col.time" }}</th><th scope="col">{{ t "report.col.throughput" }}</th><th scope="col">{{ t "report.col.result" }}</th></tr></thead>
<tbody>
{{ range .Extensions.Workloads }}
<tr>
  <th scope="row">{{ .Name }}</th>
  <td>{{ .Category }}</td>
  <td class="metric">{{ formatTime .Result }}</td>
  <td class="metric">{{ formatRate .Result }}</td>
  <td class="{{ if and .Result .Result.Error }}error{{ end }}">{{ formatText .Result }}</td>
</tr>
{{ end }}
</tbody>
</table></div>
</div>
{{ end }}

{{ if .Warnings }}
<div class="panel">
<div class="section-title">{{ t "report.console.warnings" }}</div>
<ul>
{{ range .Warnings }}
<li>{{ . }}</li>
{{ end }}
</ul>
</div>
{{ end }}

<details class="panel">
  <summary>{{ if .ZH }}论坛 Markdown{{ else }}Forum Markdown{{ end }}</summary>
  <pre id="md-source">{{ .Markdown }}</pre>
</details>
<div class="footer">
  <span>VMBench {{ .Version }}</span>
  <span>{{ .Timestamp }}</span>
</div>
<script>
(function(){
  var root = document.documentElement;
  var themeBtn = document.getElementById('theme-toggle-btn');
  var colorScheme = document.querySelector('meta[name="color-scheme"]');
  var systemDark = window.matchMedia('(prefers-color-scheme: dark)');
  themeBtn.addEventListener('click', function(){
    var system = systemDark.matches ? 'dark' : 'light';
    var current = root.getAttribute('data-theme') || system;
    var next = current === 'light' ? 'dark' : 'light';
    if (next === system) {
      root.removeAttribute('data-theme');
      colorScheme.content = 'light dark';
    } else {
      root.setAttribute('data-theme', next);
      colorScheme.content = next;
    }
  });
  var cBtn = document.getElementById('copy-md-btn');
  var mdSrc = document.getElementById('md-source');
  if (cBtn && mdSrc) {
    var orig = cBtn.textContent;
    cBtn.addEventListener('click', function(){
      function showMarkdown() {
        mdSrc.closest('details').open = true;
        mdSrc.scrollIntoView({block: 'nearest'});
      }
      if (!navigator.clipboard) {
        showMarkdown();
        return;
      }
      navigator.clipboard.writeText(mdSrc.textContent).then(function(){
        cBtn.textContent = cBtn.dataset.copied;
        setTimeout(function(){ cBtn.textContent = orig; }, 1800);
      }, showMarkdown);
    });
  }
})();
</script>
</body>
</html>`))

// WriteHTML writes a standalone HTML report.
func WriteHTML(w io.Writer, doc Document) error {
	var markdown bytes.Buffer
	if err := WriteMarkdown(&markdown, doc); err != nil {
		return err
	}
	return htmlTemplate.Execute(w, htmlReportView{Document: doc, Markdown: markdown.String(), ZH: i18n.Lang() == "zh-CN"})
}

func categoriesFromDoc(doc Document) []string {
	seen := map[string]struct{}{}
	for _, item := range doc.Results.Workloads {
		seen[item.Category] = struct{}{}
	}
	cats := make([]string, 0, len(seen))
	for cat := range seen {
		cats = append(cats, cat)
	}
	sort.Strings(cats)
	return cats
}

func workloadsInCategory(entries []WorkloadEntry, category string) []WorkloadEntry {
	var out []WorkloadEntry
	for _, e := range entries {
		if e.Category == category {
			out = append(out, e)
		}
	}
	return out
}

func formatHTMLTime(result *ResultEntry) string {
	if result == nil {
		return "-"
	}
	if result.Error != "" && result.MedianMS == 0 {
		return "ERR"
	}
	return fmt.Sprintf("%.1f ms", result.MedianMS)
}

func formatHTMLThroughput(result *ResultEntry) string {
	if result == nil || result.ThroughputPerSec <= 0 {
		return "-"
	}
	unit := strings.TrimSpace(result.ThroughputUnit)
	if unit == "" {
		unit = "ops/s"
	}
	if result.ThroughputPerSec >= 100 {
		return fmt.Sprintf("%.0f %s", result.ThroughputPerSec, unit)
	}
	return fmt.Sprintf("%.2f %s", result.ThroughputPerSec, unit)
}

func formatHTMLLatency(result *ResultEntry) string {
	if result == nil || result.AvgNSPerAccess <= 0 {
		return "-"
	}
	metric := fmt.Sprintf("%.2f ns/op", result.AvgNSPerAccess)
	if result.LatencyP99NS > 0 {
		metric += " (p99 " + formatLatencyP99NS(result.LatencyP99NS) + ")"
	}
	return metric
}

// sysExtraLine renders the secondary hardware evidence (cache hierarchy,
// primary NIC, oversell signals) as one muted line under the sys-cards grid.
// Empty when the report carries none of it — the template skips the line.
func sysExtraLine(system sysinfo.SystemInfo) string {
	var parts []string
	if cache := sysinfo.FormatCacheLine(system.CPU.CacheSizes); cache != "" {
		parts = append(parts, cache)
	}
	if nic := system.Network.PrimaryNIC(); nic != "" {
		parts = append(parts, nic)
	}
	if oversell := system.Platform.OversellSignalsText(); oversell != "" {
		parts = append(parts, oversell)
	}
	return strings.Join(parts, " · ")
}

func formatHTMLDetail(result *ResultEntry) string {
	if result == nil {
		return "-"
	}
	if strings.TrimSpace(result.Error) != "" {
		return strings.TrimSpace(result.Error)
	}
	if strings.TrimSpace(result.Detail) != "" {
		return strings.TrimSpace(result.Detail)
	}
	return "ok"
}
