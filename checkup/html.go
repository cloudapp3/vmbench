package checkup

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/internal/termui"
	"github.com/cloudapp3/vmbench/sysinfo"
)

type htmlTierView struct {
	Has   bool
	Pct   int
	Label string
	Tone  string
}

func assessHTMLWorkload(name string, val float64, unit string) htmlTierView {
	zh := i18n.Lang() == "zh-CN"
	tier, ok := termui.AssessWorkload(name, val, unit, zh)
	if !ok {
		return htmlTierView{}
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
	return htmlTierView{Has: true, Pct: pct, Label: tier.Label, Tone: tone}
}

func provinceToneClass(cell *netio.ProvinceCellResult) string {
	if cell == nil || cell.Status != "ok" {
		return "lat-muted"
	}
	if cell.PacketLoss > 0.5 || cell.AvgLatencyMs >= 160 {
		return "lat-bad"
	}
	if cell.AvgLatencyMs >= 80 {
		return "lat-warn"
	}
	return "lat-good"
}

func verdictToneClass(tone string) string {
	switch tone {
	case "good":
		return "ok"
	case "warn":
		return "warn"
	case "bad":
		return "err"
	default:
		return "muted"
	}
}

type htmlRenderContext struct {
	CheckupReport
	Verdicts []VerdictItem
	Markdown string
	ZH       bool
}

var htmlTemplate = template.Must(template.New("checkup-report").Funcs(template.FuncMap{
	"provName":    provinceDisplayName,
	"provCell":    formatProvinceCell,
	"provTone":    provinceToneClass,
	"verdictTone": verdictToneClass,
	"assessTier":  assessHTMLWorkload,
	"dbUsagePair": formatDBUsagePair,
	"dbFactors":   formatDBFactors,
	"usageCat":    usageCategoryLabel,
	"usageMatch":  usageMatchLabel,
	"defaultText": func(value, fallback string) string {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
		return fallback
	},
	"formatUnix": func(value int64) string {
		if value <= 0 {
			return "-"
		}
		return time.Unix(value, 0).UTC().Format(time.RFC3339)
	},
	"formatTime": func(value time.Time) string {
		if value.IsZero() {
			return "-"
		}
		return value.UTC().Format(time.RFC3339)
	},
	"formatDurationMS": func(value int64) string {
		if value < 0 {
			return "-"
		}
		return (time.Duration(value) * time.Millisecond).String()
	},
	"formatFloat": func(value float64, suffix string) string {
		if value <= 0 {
			return "-"
		}
		if value >= 100 {
			return fmt.Sprintf("%.0f %s", value, suffix)
		}
		return fmt.Sprintf("%.2f %s", value, suffix)
	},
	"formatThroughput": func(value float64, unit string) string {
		if value <= 0 {
			return "-"
		}
		unit = strings.TrimSpace(unit)
		if unit == "" {
			return fmt.Sprintf("%.2f", value)
		}
		return fmt.Sprintf("%.2f %s", value, unit)
	},
	"speedBarPct": func(mbps float64) int {
		if mbps <= 0 {
			return 0
		}
		p := int((mbps / 1000.0) * 100)
		if p < 6 {
			p = 6
		}
		if p > 100 {
			p = 100
		}
		return p
	},
	"formatBytes": func(value uint64) string {
		const (
			kib = uint64(1024)
			mib = kib * 1024
			gib = mib * 1024
			tib = gib * 1024
		)
		switch {
		case value >= tib:
			return fmt.Sprintf("%.2f TiB", float64(value)/float64(tib))
		case value >= gib:
			return fmt.Sprintf("%.2f GiB", float64(value)/float64(gib))
		case value >= mib:
			return fmt.Sprintf("%.2f MiB", float64(value)/float64(mib))
		case value >= kib:
			return fmt.Sprintf("%.2f KiB", float64(value)/float64(kib))
		default:
			return fmt.Sprintf("%d B", value)
		}
	},
	"statusClass": func(status string) string {
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "ok", "reachable", "open", "available", "direct":
			return "ok"
		case "restricted", "partial", "refused", "mixed", "timeout":
			return "warn"
		case "error", "failed", "no_response", "unreachable", "blocked", "invalid", "http_error":
			return "err"
		default:
			return "muted"
		}
	},
	"boolText": func(value bool) string {
		return i18n.YesNo(value)
	},
	"t":       i18n.T,
	"langTag": i18n.LanguageTag,
	"sectionLabel": func(id string) string {
		return i18n.SectionLabel(id)
	},
	"mediaStatus": func(item MediaServiceResult) string {
		if item.RawStatus == "Restricted" {
			return "restricted"
		}
		return item.Status
	},
	"traceStatus": func(value RouteRun) string {
		return value.EffectiveStatus()
	},
	"traceReached":    traceDestinationReachedText,
	"routeLineText":   RouteLineText,
	"routeLineTone":   RouteLineTone,
	"routeConfidence": routeConfidenceText,
	"cacheLine":       sysinfo.FormatCacheLine,
	"sectionNames": func(value SectionSelector) string {
		return strings.Join(value.Names(), ", ")
	},
	"formatEndpoint": func(host string, port int) string {
		host = strings.TrimSpace(host)
		if host == "" || port <= 0 {
			return host
		}
		return net.JoinHostPort(host, strconv.Itoa(port))
	},
	"upper": strings.ToUpper,
}).Parse(`<!doctype html>
<html lang="{{ langTag }}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{ t "report.sh.title" }}</title>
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
body { margin: 0; background: var(--bg); color: var(--text); font: 14px/1.55 -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, system-ui, sans-serif; font-variant-numeric: tabular-nums; }
main { width: min(1240px, calc(100% - 32px)); margin: 24px auto 52px; }
h1, h2, h3 { margin: 0; letter-spacing: -0.01em; }
h1 { font-size: 24px; font-weight: 700; }
h2 { margin-bottom: 12px; font-size: 16px; font-weight: 650; color: var(--primary); display: flex; align-items: center; justify-content: space-between; gap: 8px; }
h3 { margin: 16px 0 8px; font-size: 13.5px; color: var(--accent); }
p { margin: 6px 0; }
.hero, .section { margin-bottom: 16px; padding: 18px 20px; background: var(--surface); border: 1px solid var(--line); border-radius: 12px; }
.hero-head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; padding-bottom: 14px; border-bottom: 1px solid var(--line); }
.toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.btn { cursor: pointer; font: 12.5px/1.4 inherit; font-weight: 600; padding: 6px 12px; border-radius: 8px; border: 1px solid var(--line); background: var(--surface2); color: var(--text); transition: border-color .15s; }
.btn:hover { border-color: var(--primary); }
.btn.primary { background: var(--primary); color: #16161e; border-color: var(--primary); }
[data-theme="light"] .btn.primary { color: #ffffff; }
@media (prefers-color-scheme: light) { :root:not([data-theme]) .btn.primary { color: #ffffff; } }
.verdict-list { margin-top: 14px; display: grid; gap: 6px; }
.verdict-row { display: grid; grid-template-columns: 96px 1fr; gap: 12px; padding: 7px 10px; background: var(--surface2); border-radius: 8px; align-items: center; font-size: 13.5px; }
.v-label { color: var(--muted); font-weight: 600; font-size: 12.5px; }
.bento-2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 520px), 1fr)); gap: 16px; }
.bento-2 > .section { margin-bottom: 16px; }
.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 175px), 1fr)); gap: 12px; margin-top: 12px; }
.metric { min-width: 0; padding: 10px 12px; background: var(--surface2); border: 1px solid var(--line); border-radius: 8px; }
.metric strong { display: block; overflow-wrap: anywhere; font-size: 14.5px; margin-top: 2px; }
.label, .small { color: var(--muted); font-size: 12px; }
.badge { display: inline-block; padding: 2px 8px; border-radius: 999px; font-size: 11.5px; font-weight: 700; }
.badge.ok { color: var(--ok); background: var(--okbg); }
.badge.warn { color: var(--warn); background: var(--warnbg); }
.badge.err { color: var(--err); background: var(--errbg); }
.badge.muted { color: var(--muted); background: var(--surface2); }
.bar-track { width: 72px; height: 7px; background: var(--surface2); border: 1px solid var(--line); border-radius: 999px; overflow: hidden; display: inline-block; vertical-align: middle; margin-right: 6px; }
.bar-fill { display: block; height: 100%; border-radius: 999px; background: var(--ok); }
.bar-fill.warn { background: var(--warn); }
.bar-fill.err { background: var(--err); }
.table-wrap { width: 100%; overflow-x: auto; }
table { width: 100%; border-collapse: collapse; font-size: 13px; }
th, td { padding: 8px 8px; border-bottom: 1px solid var(--line); text-align: left; vertical-align: middle; overflow-wrap: anywhere; }
th { color: var(--muted); background: var(--surface2); font-size: 11px; text-transform: uppercase; letter-spacing: 0.03em; }
tr:last-child td { border-bottom: 0; }
td.lat-good { color: var(--ok); font-weight: 600; }
td.lat-warn { color: var(--warn); font-weight: 600; }
td.lat-bad { color: var(--err); font-weight: 600; }
td.lat-muted { color: var(--muted); }
.media-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, max(210px, calc((100% - 16px) / 3))), 1fr)); gap: 8px; margin-top: 10px; }
.media-chip { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 8px 11px; background: var(--surface2); border: 1px solid var(--line); border-radius: 8px; font-size: 13px; }
.media-name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
details.drawer { margin-top: 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface2); padding: 8px 12px; }
details.drawer > summary { cursor: pointer; font-weight: 600; font-size: 12.5px; color: var(--muted); user-select: none; }
details.drawer[open] > summary { margin-bottom: 10px; color: var(--accent); }
code { font: 12px/1.45 "JetBrains Mono", ui-monospace, SFMono-Regular, Consolas, monospace; color: var(--accent); }
.error { color: var(--err); }
.subsection { margin-top: 12px; }
ul { margin: 8px 0 0; padding-left: 20px; }
@media (max-width: 640px) { main { width: 100%; margin: 0; } .hero, .section { border-radius: 0; border-width: 0 0 1px; padding: 14px; margin-bottom: 0; } .verdict-row { grid-template-columns: 1fr; gap: 4px; } }
</style>
</head>
<body><main>
<section class="hero">
  <div class="hero-head">
    <div>
      <h1>{{ t "report.sh.hero" }} <span class="badge {{ statusClass .Status }}">{{ defaultText .Status (t "common.unknown") }}</span></h1>
      <p class="small">{{ t "report.sh.heroSub" }} · vmbench {{ defaultText .App.Version (t "common.unknown") }} · {{ formatDurationMS .DurationMS }}</p>
    </div>
    <div class="toolbar">
      {{ if .Markdown }}<button type="button" class="btn primary" id="copy-md-btn" data-copied="{{ if .ZH }}已复制{{ else }}Copied{{ end }}">{{ if .ZH }}复制论坛 Markdown{{ else }}Copy Forum Markdown{{ end }}</button>{{ end }}
      <button type="button" class="btn" id="theme-toggle-btn">{{ if .ZH }}切换明暗主题{{ else }}Toggle Theme{{ end }}</button>
    </div>
  </div>

  {{ if .Verdicts }}
  <div class="verdict-list">
    {{ range .Verdicts }}
    <div class="verdict-row">
      <span class="v-label">{{ .Label }}</span>
      <span>{{ if ne .Tone "neutral" }}<span class="badge {{ verdictTone .Tone }}">●</span> {{ end }}{{ .Text }}</span>
    </div>
    {{ end }}
  </div>
  {{ else }}
  <p>{{ defaultText .Message "-" }}</p>
  {{ end }}

  <div class="grid">
    <div class="metric"><span class="label">{{ t "report.sh.host" }}</span><strong>{{ defaultText .System.OS.Hostname "-" }}</strong><span class="small">{{ defaultText .System.OS.Name (t "report.sh.unknownOS") }} / {{ defaultText .System.OS.Kernel (t "report.sh.unknownKernel") }}</span></div>
    <div class="metric"><span class="label">{{ t "report.label.cpu" }}</span><strong>{{ defaultText .System.CPU.Model "-" }}</strong><span class="small">{{ .System.CPU.PhysicalCores }} cores / {{ .System.CPU.LogicalCores }} threads / {{ defaultText .System.CPU.Arch "-" }}{{ with cacheLine .System.CPU.CacheSizes }} / {{ . }}{{ end }}</span></div>
    <div class="metric"><span class="label">{{ t "report.label.memory" }}</span><strong>{{ formatBytes .System.Memory.TotalBytes }}</strong><span class="small">{{ defaultText .System.Memory.Type (t "report.sh.typeUnknown") }} / {{ .System.Memory.FreqMHz }} MHz / {{ .System.Memory.Channels }} channels</span></div>
    <div class="metric"><span class="label">{{ t "report.sh.virtualization" }}</span><strong>{{ defaultText .System.Virtualization.System (t "common.unknown") }}</strong><span class="small">{{ t "report.sh.role" }} {{ defaultText .System.Virtualization.RoleDisplay (t "common.unknown") }}</span></div>
    {{ with .System.Network.PrimaryNIC }}<div class="metric"><span class="label">{{ t "report.label.nic" }}</span><strong>{{ . }}</strong></div>{{ end }}
    {{ with .System.Platform.OversellSignals }}<div class="metric"><span class="label">{{ t "report.label.oversell" }}</span>{{ range . }}<span class="badge {{ if .Risk }}warn{{ else }}ok{{ end }}">{{ .Key }} {{ .State }}</span> {{ end }}</div>{{ end }}
  </div>

  <details class="drawer">
    <summary>{{ if .ZH }}展开运行元数据与模块执行状态{{ else }}Run Metadata & Section Status{{ end }} ({{ defaultText .Message "-" }})</summary>
    <div class="grid">
      <div class="metric"><span class="label">{{ t "report.sh.reportID" }}</span><strong><code>{{ defaultText .ReportID (t "status.legacy") }}</code></strong></div>
      <div class="metric"><span class="label">{{ t "report.sh.schema" }}</span><strong>{{ .SchemaVersion }}</strong></div>
      <div class="metric"><span class="label">{{ t "report.sh.started" }}</span><strong>{{ if .StartedAt.IsZero }}{{ formatUnix .StartedTime }}{{ else }}{{ formatTime .StartedAt }}{{ end }}</strong></div>
      <div class="metric"><span class="label">{{ t "report.sh.finished" }}</span><strong>{{ if .FinishedAt.IsZero }}{{ formatUnix .FinishedTime }}{{ else }}{{ formatTime .FinishedAt }}{{ end }}</strong></div>
      <div class="metric"><span class="label">{{ t "report.checkup.preset" }}</span><strong>{{ defaultText .Config.Preset (t "status.custom") }}</strong><span class="small">IP {{ defaultText .Config.IPVersion "v4" }} / {{ .Config.Iterations }} iterations</span></div>
      <div class="metric"><span class="label">{{ t "report.checkup.sections" }}</span><strong>{{ sectionNames .Config.Sections }}</strong><span class="small">timeout {{ .Config.TimeoutMS }} ms</span></div>
      <div class="metric"><span class="label">{{ t "report.sh.nodeCatalog" }}</span><strong>{{ defaultText .Config.CatalogRevision (t "report.sh.notUsed") }}</strong><span class="small">source {{ defaultText .Config.CatalogSource "-" }} / {{ len .Config.NodeIDs }} selected nodes</span></div>
    </div>
    {{ if .Config.NodeIDs }}<p class="small"><strong>{{ t "report.sh.selectedNodeIDs" }}:</strong> {{ range .Config.NodeIDs }}<code>{{ . }}</code> {{ end }}</p>{{ end }}
    <p class="small">Build commit {{ defaultText .App.Commit "unknown" }} / build time {{ defaultText .App.BuildTime "unknown" }}</p>
    <div class="table-wrap" style="margin-top:8px"><table><thead><tr><th>{{ t "report.sh.section" }}</th><th>{{ t "report.sh.enabled" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.checkup.col.message" }}</th></tr></thead><tbody>
      <tr><td>{{ sectionLabel "hardware" }}</td><td>{{ boolText .Hardware.Enabled }}</td><td><span class="badge {{ statusClass .Hardware.Status }}">{{ defaultText .Hardware.Status "unknown" }}</span></td><td>{{ defaultText .Hardware.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "network_info" }}</td><td>{{ boolText .NetworkInfo.Enabled }}</td><td><span class="badge {{ statusClass .NetworkInfo.Status }}">{{ defaultText .NetworkInfo.Status "unknown" }}</span></td><td>{{ defaultText .NetworkInfo.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "route" }}</td><td>{{ boolText .Route.Enabled }}</td><td><span class="badge {{ statusClass .Route.Status }}">{{ defaultText .Route.Status "unknown" }}</span></td><td>{{ defaultText .Route.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "ping" }}</td><td>{{ boolText .Ping.Enabled }}</td><td><span class="badge {{ statusClass .Ping.Status }}">{{ defaultText .Ping.Status "unknown" }}</span></td><td>{{ defaultText .Ping.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "speed" }}</td><td>{{ boolText .Speed.Enabled }}</td><td><span class="badge {{ statusClass .Speed.Status }}">{{ defaultText .Speed.Status "unknown" }}</span></td><td>{{ defaultText .Speed.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "ip_quality" }}</td><td>{{ boolText .IPQuality.Enabled }}</td><td><span class="badge {{ statusClass .IPQuality.Status }}">{{ defaultText .IPQuality.Status "unknown" }}</span></td><td>{{ defaultText .IPQuality.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "reachability" }}</td><td>{{ boolText .Reachability.Enabled }}</td><td><span class="badge {{ statusClass .Reachability.Status }}">{{ defaultText .Reachability.Status "unknown" }}</span></td><td>{{ defaultText .Reachability.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "mail" }}</td><td>{{ boolText .Mail.Enabled }}</td><td><span class="badge {{ statusClass .Mail.Status }}">{{ defaultText .Mail.Status "unknown" }}</span></td><td>{{ defaultText .Mail.Message "-" }}</td></tr>
      <tr><td>{{ sectionLabel "media" }}</td><td>{{ boolText .Media.Enabled }}</td><td><span class="badge {{ statusClass .Media.Status }}">{{ defaultText .Media.Status "unknown" }}</span></td><td>{{ defaultText .Media.Message "-" }}</td></tr>
    </tbody></table></div>
  </details>

</section>

<div class="bento-2">
{{ with .Hardware.Report }}
<section class="section">
  <h2><span>{{ t "checkup.section.hardware" }} · {{ t "report.sh.workloads" }}</span></h2>
  <div class="table-wrap"><table><thead><tr><th>{{ t "report.sh.name" }}</th><th>{{ t "report.checkup.col.throughput" }}</th><th>{{ t "report.checkup.col.latency" }}</th><th>Tier</th><th>{{ t "report.sh.detail" }}</th></tr></thead><tbody>
  {{ range $w := .Results.Workloads }}<tr><td><strong>{{ .Name }}</strong><br><span class="small">{{ .Category }}{{ with .Result }} · {{ .Iterations }}x · {{ formatFloat .MedianMS "ms" }}{{ end }}</span></td>{{ with .Result }}<td><strong>{{ formatThroughput .ThroughputPerSec .ThroughputUnit }}</strong></td><td>{{ formatFloat .AvgNSPerAccess "ns" }}</td><td>{{ $tier := assessTier $w.Name .ThroughputPerSec .ThroughputUnit }}{{ if $tier.Has }}<span class="bar-track"><span class="bar-fill {{ $tier.Tone }}" style="width:{{ $tier.Pct }}%"></span></span><span class="badge {{ $tier.Tone }}">{{ $tier.Label }}</span>{{ else }}-{{ end }}</td><td>{{ if .Error }}<span class="error">{{ .Error }}</span>{{ else }}<span class="small">{{ defaultText .Detail "-" }}</span>{{ end }}</td>{{ else }}<td>-</td><td>-</td><td>-</td><td class="error">{{ t "report.sh.missingResult" }}</td>{{ end }}</tr>{{ end }}
  {{ range .Extensions.Workloads }}<tr><td><strong>{{ .Name }}</strong><br><span class="small">{{ .Category }}</span></td>{{ with .Result }}<td><strong>{{ formatThroughput .ThroughputPerSec .ThroughputUnit }}</strong></td><td>{{ formatFloat .AvgNSPerAccess "ns" }}</td><td>-</td><td>{{ if .Error }}<span class="error">{{ .Error }}</span>{{ else }}<span class="small">{{ defaultText .Detail "-" }}</span>{{ end }}</td>{{ else }}<td>-</td><td>-</td><td>-</td><td class="error">{{ t "report.sh.missingResult" }}</td>{{ end }}</tr>{{ end }}
  </tbody></table></div>
</section>
{{ end }}

{{ with .IPQuality.Result }}
<section class="section"><h2><span>{{ sectionLabel "ip_quality" }}</span>{{ with .Score }}<span class="badge ok">{{ .Total }}/{{ .MaxTotal }} ({{ .Level }})</span>{{ end }}</h2>
  {{ with .BasicInfo }}<div class="grid"><div class="metric"><span class="label">IP</span><strong><code>{{ defaultText .IP "-" }}</code></strong><span class="small">source {{ defaultText .Source "unknown" }}</span></div><div class="metric"><span class="label">{{ t "report.checkup.col.asn" }}</span><strong>{{ .ASN }}</strong><span class="small">{{ defaultText .Org .ISP }}</span></div><div class="metric"><span class="label">{{ t "report.sh.location" }}</span><strong>{{ defaultText .CountryCode .Country }}</strong></div><div class="metric"><span class="label">{{ t "report.sh.flags" }}</span><strong>hosting={{ boolText .Hosting }} / proxy={{ boolText .Proxy }}</strong><span class="error">{{ .Error }}</span></div></div>{{ end }}
  {{ with .Usage }}<p style="margin-top:12px"><strong>{{ t "report.ipUsage.label" }}:</strong> {{ t "report.ipUsage.asnType" }} = <code>{{ usageCat .ASNType }}</code> · {{ t "report.ipUsage.companyType" }} = <code>{{ usageCat .CompanyType }}</code> <span class="badge {{ if .Consistent }}ok{{ else }}warn{{ end }}">{{ usageMatch .MatchStatus }}</span></p>{{ end }}
  {{ if .Databases }}<h3 id="risk-databases-title">{{ t "report.ipMultiDB.col.db" }}</h3><div class="table-wrap" tabindex="0" role="region" aria-labelledby="risk-databases-title"><table><thead><tr><th scope="col">{{ t "report.ipMultiDB.col.db" }}</th><th scope="col">{{ t "report.ipMultiDB.col.score" }}</th><th scope="col">{{ t "report.ipMultiDB.col.usage" }}</th><th scope="col">{{ t "report.ipMultiDB.col.factors" }}</th><th scope="col">{{ t "report.checkup.col.country" }}</th></tr></thead><tbody>{{ range .Databases }}<tr><th scope="row">{{ .Database }}</th><td>{{ defaultText .Score .Status }}</td><td>{{ dbUsagePair . }}</td><td>{{ dbFactors . }}</td><td>{{ defaultText .CountryCode "-" }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
  {{ with .RiskSummary }}<details class="drawer"><summary>{{ t "report.sh.riskEvidence" }} · DNSBL ({{ .DNSBLListedCount }})</summary><p>{{ defaultText .Summary "-" }}</p><div class="table-wrap"><table><tbody><tr><th>{{ t "report.sh.riskLevel" }}</th><td>{{ defaultText .RiskLevel "unknown" }}</td><th>DNSBL</th><td>{{ boolText .DNSBLSupported }} via {{ defaultText .DNSBLTool "-" }}</td><th>{{ t "report.sh.listed" }}</th><td>{{ .DNSBLListedCount }} {{ range .DNSBLListed }}<code>{{ . }}</code> {{ end }}</td></tr><tr><th>{{ t "report.sh.dnsblDetail" }}</th><td colspan="5">{{ defaultText .DNSBLMessage "-" }}</td></tr></tbody></table></div></details>{{ end }}
  {{ with .IPAPIIS }}{{ if .Supported }}<p class="small" style="margin-top:8px"><strong>{{ t "report.sh.ipapiCross" }}:</strong> {{ defaultText .Company "-" }} / {{ defaultText .ASN "-" }} / {{ defaultText .Location "-" }}</p>{{ end }}{{ end }}
  {{ if or .SecurityCheck .Sources .MailPorts }}
  <details class="drawer"><summary>{{ t "report.sh.evidenceSources" }}</summary>
    {{ with .SecurityCheck }}<h3>{{ t "report.sh.securityCheck" }}</h3><p class="small"><span class="badge {{ statusClass .Status }}">{{ .Status }}</span> {{ defaultText .Message "" }} {{ if .Binary }}via <code>{{ .Binary }}</code>{{ end }}</p>{{ if .Fields }}<div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.field" }}</th><th>{{ t "report.checkup.col.value" }}</th></tr></thead><tbody>{{ range .Fields }}<tr><td>{{ .Name }}</td><td>{{ .Value }}</td></tr>{{ end }}</tbody></table></div>{{ end }}{{ if .Raw }}<details><summary>Raw output</summary><pre>{{ .Raw }}</pre></details>{{ end }}{{ end }}
    {{ if .Sources }}<h3>{{ t "report.sh.evidenceSources" }}</h3><div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.source" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.checkup.col.message" }}</th></tr></thead><tbody>{{ range .Sources }}<tr><td>{{ .Source }}</td><td><span class="badge {{ statusClass .Status }}">{{ .Status }}</span></td><td>{{ defaultText .Message "-" }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
    {{ if .MailPorts }}<h3>{{ t "report.sh.ipqMailProbe" }}</h3><div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.port" }}</th><th>{{ t "report.checkup.col.target" }}</th><th>{{ t "report.checkup.col.method" }}</th><th>{{ t "report.checkup.col.latency" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.checkup.col.message" }}</th></tr></thead><tbody>{{ range .MailPorts }}<tr><td>{{ .Port }}</td><td>{{ defaultText .Target "-" }}</td><td>{{ defaultText .Method "-" }}</td><td>{{ formatFloat .LatencyMs "ms" }}</td><td><span class="badge {{ statusClass .Status }}">{{ defaultText .Status (t "common.unknown") }}</span></td><td>{{ defaultText .Message "-" }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
  </details>
  {{ end }}
</section>
{{ end }}
</div>

{{ with .Speed.Result }}
<section class="section"><h2><span>{{ sectionLabel "speed" }} · {{ t "report.sh.evidence" }}</span></h2>
  {{ with .Summary }}<div class="grid"><div class="metric"><span class="label">{{ t "report.sh.download" }}</span><strong>{{ formatFloat .DownloadMbps "Mbps" }}</strong></div><div class="metric"><span class="label">{{ t "report.sh.upload" }}</span><strong>{{ formatFloat .UploadMbps "Mbps" }}</strong></div><div class="metric"><span class="label">{{ t "report.checkup.col.latency" }}</span><strong>{{ formatFloat .LatencyMs "ms" }}</strong></div><div class="metric"><span class="label">{{ t "report.sh.aggregation" }}</span><strong>{{ defaultText .Aggregation (t "report.sh.singleProvider") }}</strong></div></div>{{ end }}
  {{ if .Groups }}<h3>{{ t "report.sh.providerGroups" }}</h3><div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.provider" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.sh.available" }}</th><th>{{ t "report.checkup.col.fail" }}</th><th>{{ t "report.sh.download" }}</th><th>{{ t "report.sh.upload" }}</th><th>{{ t "report.checkup.col.latency" }}</th><th>{{ t "report.checkup.col.message" }}</th></tr></thead><tbody>{{ range .Groups }}<tr><td>{{ defaultText .ProviderLabel .Provider }}</td><td><span class="badge {{ statusClass .Status }}">{{ defaultText .Status (t "common.unknown") }}</span></td><td>{{ .Available }}</td><td>{{ .Failed }}</td>{{ with .Summary }}<td>{{ formatFloat .DownloadMbps "Mbps" }}</td><td>{{ formatFloat .UploadMbps "Mbps" }}</td><td>{{ formatFloat .LatencyMs "ms" }}</td>{{ else }}<td>-</td><td>-</td><td>-</td>{{ end }}<td>{{ defaultText .Message "-" }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
  {{ if .Providers }}<h3>{{ t "report.sh.providerResults" }}</h3><div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.region" }}</th><th>{{ t "report.checkup.col.node" }}</th><th>{{ t "report.sh.download" }}</th><th>{{ t "report.sh.upload" }}</th><th>{{ t "report.checkup.col.latency" }}</th><th>{{ t "report.checkup.col.status" }}</th></tr></thead><tbody>{{ range .Providers }}<tr><td><strong>{{ defaultText .Region (defaultText .ProviderLabel .Provider) }}</strong><br><span class="small">{{ .ID }} · {{ defaultText .Kind "-" }}</span></td><td>{{ defaultText .Node .NodeID }}<br><span class="small"><code>{{ defaultText .Endpoint "-" }}</code></span></td><td>{{ if gt .DownloadMbps 0.0 }}<span class="bar-track"><span class="bar-fill" style="width:{{ speedBarPct .DownloadMbps }}%"></span></span>{{ end }}<strong>{{ formatFloat .DownloadMbps "Mbps" }}</strong></td><td>{{ formatFloat .UploadMbps "Mbps" }}</td><td>{{ formatFloat .LatencyMs "ms" }}</td><td><span class="badge {{ statusClass .Status }}">{{ defaultText .Status (t "common.unknown") }}</span>{{ if .Message }} <span class="small">{{ .Message }}</span>{{ end }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
</section>
{{ end }}

{{ if .Route.Results }}
<section class="section"><h2><span>{{ sectionLabel "route" }} · {{ t "report.sh.evidence" }}</span></h2>
  <div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.target" }}</th><th>{{ t "report.checkup.col.resolved" }}</th><th>{{ t "report.checkup.col.line" }}</th><th>{{ t "report.checkup.col.confidence" }}</th><th>{{ t "report.checkup.col.status" }}</th></tr></thead><tbody>
  {{ range .Route.Results }}<tr><td><strong>{{ defaultText .Target.Name "-" }}</strong><br><span class="small">{{ .Target.City }} / {{ .Target.Carrier }} / AS{{ .Target.AS }}</span></td><td><code>{{ defaultText .ResolvedTarget "unknown" }}</code></td><td><span class="badge {{ routeLineTone . }}">{{ routeLineText . }}</span></td><td>{{ routeConfidence .Classification }}</td><td><span class="badge {{ statusClass (traceStatus .) }}">{{ traceStatus . }}</span></td></tr>{{ end }}
  </tbody></table></div>
  {{ range .Route.Results }}
  <details class="drawer subsection">
    <summary>{{ .Target.Name }} ({{ defaultText .ResolvedTarget "unknown" }}) · {{ routeLineText . }} · {{ len .Hops }} hops</summary>
    <p class="small"><code>{{ defaultText .Target.ID "legacy" }}</code> / {{ .Target.City }} / {{ .Target.Carrier }} / AS{{ .Target.AS }} / {{ defaultText .Target.IPFamily "-" }} / catalog {{ defaultText .Target.Protocol "-" }} / probe {{ defaultText .ProbeProtocol "unknown" }} via {{ defaultText .ProbeTool "unknown" }} / {{ defaultText .Target.Source "-" }} / requested <code>{{ formatEndpoint .Target.Endpoint .Target.Port }}</code> / resolved <code>{{ defaultText .ResolvedTarget "unknown" }}</code> / destination reached {{ traceReached .DestinationReached }}{{ if .Classification }} / line <code>{{ .Classification.Code }}</code> ({{ .Classification.Confidence }}){{ if .ObservedASNs }} / ASNs {{ .ObservedASNs }}{{ end }}{{ end }}</p>
    {{ if .Error }}<p class="error">{{ .Error }}</p>{{ end }}
    {{ if .Hops }}<div class="table-wrap"><table><thead><tr><th>TTL</th><th>IP</th><th>{{ t "report.checkup.col.asn" }}</th><th>RTT</th><th>{{ t "report.sh.timeout" }}</th></tr></thead><tbody>{{ range .Hops }}<tr><td>{{ .TTL }}</td><td><code>{{ defaultText .IP "-" }}</code></td><td>{{ if .ASN }}<span class="badge ok">{{ .ASN }}</span>{{ else }}-{{ end }}</td><td>{{ formatFloat .RTTMs "ms" }}</td><td>{{ boolText .Timeout }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
  </details>
  {{ end }}
</section>
{{ end }}

{{ with .Ping.ProvinceMatrix }}{{ if .Rows }}
<section class="section"><h2 id="province-title"><span>{{ t "report.ping.provinceTitle" }} ({{ .PayloadBytes }}B · {{ .OKCells }}/{{ .TotalCells }})</span></h2>
<div class="table-wrap" tabindex="0" role="region" aria-labelledby="province-title"><table><thead><tr><th scope="col">{{ t "report.ping.col.province" }}</th><th scope="col">{{ t "report.ping.col.ct" }}</th><th scope="col">{{ t "report.ping.col.cu" }}</th><th scope="col">{{ t "report.ping.col.cm" }}</th><th scope="col">{{ t "report.ping.col.probeMode" }}</th></tr></thead><tbody>
{{ range .Rows }}<tr><th scope="row">{{ provName . }}</th><td class="{{ provTone .CT }}">{{ provCell .CT }}</td><td class="{{ provTone .CU }}">{{ provCell .CU }}</td><td class="{{ provTone .CM }}">{{ provCell .CM }}</td><td><code>{{ .DominantProtocol }}</code></td></tr>{{ end }}
</tbody>
{{ with .CarrierAvgMs }}<tfoot><tr><th scope="row">{{ t "report.ping.provinceAvg" }}</th><td><strong>{{ formatFloat (index . "ct") "ms" }}</strong></td><td><strong>{{ formatFloat (index . "cu") "ms" }}</strong></td><td><strong>{{ formatFloat (index . "cm") "ms" }}</strong></td><td></td></tr></tfoot>{{ end }}
</table></div></section>
{{ end }}{{ end }}

{{ if .Ping.Results }}
<section class="section"><h2><span>{{ sectionLabel "ping" }} · {{ t "report.sh.evidence" }}</span></h2><div class="table-wrap"><table><thead><tr><th>ID</th><th>{{ t "report.checkup.col.target" }}</th><th>{{ t "report.checkup.col.city" }}</th><th>{{ t "report.checkup.col.carrier" }}</th><th>{{ t "report.sh.family" }}</th><th>{{ t "report.checkup.col.connection" }}</th><th>{{ t "report.sh.average" }}</th><th>{{ t "report.checkup.col.jitter" }}</th><th>{{ t "report.checkup.col.loss" }}</th><th>{{ t "report.sh.sentReceived" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.checkup.col.message" }}</th></tr></thead><tbody>
{{ range .Ping.Results }}<tr><td>{{ defaultText .ID "-" }}<br><span class="small">catalog {{ defaultText .Protocol "-" }} / probe {{ defaultText .ProbeProtocol "unknown" }} via {{ defaultText .ProbeTool "unknown" }} / {{ defaultText .Source "-" }}</span></td><td>{{ defaultText .Name .Target }}<br><code>{{ formatEndpoint .Target .Port }}</code></td><td>{{ defaultText .City "-" }}</td><td>{{ defaultText .Carrier "-" }} / AS{{ .ASN }}</td><td>{{ defaultText .IPFamily "-" }}</td><td><span class="badge {{ statusClass .ConnectionState }}">{{ defaultText .ConnectionState "unknown" }}</span></td><td>{{ formatFloat .AvgLatencyMs "ms" }}</td><td>{{ formatFloat .JitterMs "ms" }}</td><td>{{ printf "%.1f%%" .PacketLoss }}</td><td>{{ .Sent }}/{{ .Received }}</td><td><span class="badge {{ statusClass .Status }}">{{ defaultText .Status (t "common.unknown") }}</span></td><td>{{ defaultText .Message "-" }}</td></tr>{{ end }}
</tbody></table></div></section>
{{ end }}

{{ with .Media.Result }}
<section class="section"><h2><span>{{ sectionLabel "media" }} ({{ defaultText .Set "default" }})</span><span class="small">{{ .Summary.Available }} ok · {{ .Summary.Restricted }} restricted · {{ .Summary.Blocked }} blocked{{ if .Summary.Timeout }} · {{ .Summary.Timeout }} timeout{{ end }}</span></h2>
  {{ if .Items }}
  <div class="media-grid">
    {{ range .Items }}
    <div class="media-chip" title="{{ defaultText .Message .RawStatus }}">
      <span class="media-name">{{ defaultText .Title .ID }}</span>
      <span>
        {{ if .Region }}<code>{{ upper .Region }}</code> {{ end }}
        <span class="badge {{ statusClass (mediaStatus .) }}">{{ mediaStatus . }}</span>
      </span>
    </div>
    {{ end }}
  </div>
  {{ end }}
</section>
{{ end }}

<div class="bento-2">
{{ with .NetworkInfo.Result }}
<section class="section">
  <h2><span>{{ sectionLabel "network_info" }}</span></h2>
  <h3>{{ t "report.sh.publicAddresses" }}</h3>
  <div class="table-wrap"><table><thead><tr><th>{{ t "report.sh.family" }}</th><th>{{ t "report.checkup.col.address" }}</th><th>{{ t "report.checkup.col.asn" }}</th><th>{{ t "report.checkup.col.organization" }}</th><th>{{ t "report.checkup.col.country" }}</th></tr></thead><tbody>
    {{ with .PublicIPv4 }}<tr><td>{{ .IPVersion }}</td><td><code>{{ .IP }}</code></td><td>{{ .ASN }}</td><td>{{ defaultText .Org .ISP }}</td><td>{{ defaultText .CountryCode .Country }}</td></tr>{{ end }}
    {{ with .PublicIPv6 }}<tr><td>{{ .IPVersion }}</td><td><code>{{ .IP }}</code></td><td>{{ .ASN }}</td><td>{{ defaultText .Org .ISP }}</td><td>{{ defaultText .CountryCode .Country }}</td></tr>{{ end }}
  </tbody></table></div>
  {{ with .IPBGP }}<h3>{{ t "report.sh.ipBgp" }}</h3><p><strong>{{ defaultText .ASN "-" }}</strong> {{ defaultText .NetworkName "" }} <span class="badge {{ statusClass .Status }}">{{ .Status }}</span>{{ if .Prefixes }} · prefix <code>{{ range .Prefixes }}{{ . }} {{ end }}</code>{{ end }}{{ if .RIR }} · {{ .RIR }}{{ end }}{{ if .RegistrationDate }} · registered {{ .RegistrationDate }}{{ end }}{{ if .Tier1Upstreams }} · {{ .Tier1Upstreams }} Tier 1 upstreams{{ end }}</p>{{ end }}
  <details class="drawer">
    <summary>NAT / STUN / BGP Peers & Interface Evidence</summary>
    {{ if .LocalGlobalAddresses }}<h3>{{ t "report.sh.localAddresses" }}</h3><div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.localInterface" }}</th><th>{{ t "report.sh.family" }}</th><th>{{ t "report.checkup.col.address" }}</th><th>{{ t "report.checkup.col.private" }}</th></tr></thead><tbody>{{ range .LocalGlobalAddresses }}<tr><td>{{ .Interface }}</td><td>{{ .IPVersion }}</td><td><code>{{ .Address }}</code></td><td>{{ boolText .Private }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
    {{ if .NAT }}<h3>{{ t "report.sh.natHeuristic" }}</h3><div class="table-wrap"><table><thead><tr><th>{{ t "report.sh.family" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.checkup.col.method" }}</th><th>{{ t "report.checkup.col.publicIP" }}</th><th>{{ t "report.checkup.col.localIP" }}</th><th>{{ t "report.checkup.col.reason" }}</th></tr></thead><tbody>{{ range .NAT }}<tr><td>{{ .IPVersion }}</td><td><span class="badge {{ statusClass .Status }}">{{ .Status }}</span></td><td>{{ .Method }}</td><td><code>{{ defaultText .PublicIP "-" }}</code></td><td><code>{{ defaultText .LocalIP "-" }}</code></td><td>{{ .Reason }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
    {{ with .STUNNAT }}<h3>{{ t "report.sh.stunNAT" }}</h3><p>{{ if eq .Status "skipped" }}<span class="badge {{ statusClass .Status }}">{{ .Status }}</span>{{ if .Message }} · {{ .Message }}{{ end }}{{ else }}<strong>{{ defaultText .NATType (t "report.sh.inconclusive") }}</strong> <span class="badge {{ statusClass .Status }}">{{ .Status }}</span>{{ if .MappingBehavior }} · mapping {{ .MappingBehavior }}{{ end }}{{ if .FilteringBehavior }} · filtering {{ .FilteringBehavior }}{{ end }} ({{ .Successful }} ok / {{ .Failed }} failed){{ end }}</p>{{ if .Results }}<div class="table-wrap"><table><thead><tr><th>{{ t "report.sh.server" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.sh.natType" }}</th><th>{{ t "report.checkup.col.error" }}</th></tr></thead><tbody>{{ range .Results }}<tr><td><code>{{ .Server }}</code></td><td><span class="badge {{ statusClass .Status }}">{{ .Status }}</span></td><td>{{ defaultText .NATType "-" }}</td><td>{{ defaultText .Error "-" }}</td></tr>{{ end }}</tbody></table></div>{{ end }}{{ end }}
    {{ with .IPBGP }}{{ if .Relationships }}<div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.relationship" }}</th><th>{{ t "report.checkup.col.asn" }}</th><th>{{ t "report.checkup.col.name" }}</th><th>{{ t "report.checkup.col.source" }}</th></tr></thead><tbody>{{ range .Relationships }}<tr><td>{{ defaultText .Kind "-" }}</td><td>{{ defaultText .ASN "-" }}</td><td>{{ defaultText .Name "-" }}{{ if .Tier1 }} <span class="badge ok">Tier 1</span>{{ end }}</td><td>{{ defaultText .Source "-" }}</td></tr>{{ end }}</tbody></table></div>{{ end }}{{ end }}
    {{ with .CIDRNeighbors }}{{ if and (ne .Status "unavailable") (ne .Status "unsupported") }}<h3>{{ t "report.sh.activeNeighbors" }}</h3><p><span class="badge {{ statusClass .Status }}">{{ .Status }}</span>{{ if .SubnetActive }} · {{ .SubnetActive }}/{{ .SubnetTotal }} in <code>{{ .SubnetPrefix }}</code>{{ end }}{{ if .PrefixActive }}{{ if .AnnouncedPrefix }} · {{ .PrefixActive }}/{{ .PrefixTotal }} in <code>{{ .AnnouncedPrefix }}</code>{{ end }}{{ end }}</p>{{ end }}{{ end }}
    {{ with .IPv6Subnet }}{{ if ne .Status "unsupported" }}<h3>{{ t "report.sh.ipv6Subnet" }}</h3><p><span class="badge {{ statusClass .Status }}">{{ .Status }}</span>{{ if .PrefixLength }} · on-link prefix <code>/{{ .PrefixLength }}</code>{{ end }}</p>{{ end }}{{ end }}
    {{ if .Providers }}<h3>{{ t "report.sh.evidenceProviders" }}</h3><div class="table-wrap"><table><thead><tr><th>ID</th><th>{{ t "report.checkup.col.kind" }}</th><th>{{ t "report.sh.family" }}</th><th>{{ t "report.checkup.col.status" }}</th><th>{{ t "report.checkup.col.error" }}</th></tr></thead><tbody>{{ range .Providers }}<tr><td>{{ .ID }}</td><td>{{ .Kind }}</td><td>{{ defaultText .IPVersion "-" }}</td><td><span class="badge {{ statusClass .Status }}">{{ .Status }}</span></td><td class="error">{{ defaultText .Error "-" }}</td></tr>{{ end }}</tbody></table></div>{{ end }}
  </details>
</section>
{{ end }}

<div>
{{ if .Reachability.Results }}
<section class="section"><h2><span>{{ sectionLabel "reachability" }}</span></h2><div class="table-wrap"><table><thead><tr><th>ID</th><th>{{ t "report.checkup.col.category" }}</th><th>{{ t "report.checkup.col.endpoint" }}</th><th>{{ t "report.checkup.col.latency" }}</th><th>{{ t "report.checkup.col.status" }}</th></tr></thead><tbody>{{ range .Reachability.Results }}<tr><td><strong>{{ .ID }}</strong></td><td>{{ .Category }} ({{ .Protocol }})</td><td><code>{{ .Endpoint }}</code></td><td>{{ formatFloat .LatencyMs "ms" }}</td><td><span class="badge {{ statusClass .Status }}">{{ .Status }}</span>{{ if .Error }} <span class="error small">{{ .Error }}</span>{{ end }}</td></tr>{{ end }}</tbody></table></div></section>
{{ end }}

{{ if .Mail.Results }}
<section class="section"><h2><span>{{ sectionLabel "mail" }}</span></h2><div class="table-wrap"><table><thead><tr><th>{{ t "report.checkup.col.port" }}</th><th>{{ t "report.checkup.col.target" }}</th><th>{{ t "report.checkup.col.latency" }}</th><th>{{ t "report.checkup.col.status" }}</th></tr></thead><tbody>{{ range .Mail.Results }}<tr><td><strong>{{ .Port }}</strong> ({{ defaultText .Title "-" }})</td><td>{{ defaultText .Target "-" }}</td><td>{{ formatFloat .LatencyMs "ms" }}</td><td><span class="badge {{ statusClass .Status }}">{{ defaultText .Status (t "common.unknown") }}</span> {{ if .Message }}<span class="small">{{ .Message }}</span>{{ end }}</td></tr>{{ end }}</tbody></table></div></section>
{{ end }}
</div>
</div>

{{ if .Warnings }}
<section class="section"><h2><span>{{ t "report.checkup.warnings" }}</span></h2><ul>{{ range .Warnings }}<li>{{ . }}</li>{{ end }}</ul></section>
{{ end }}
{{ if .Markdown }}<details class="section"><summary>{{ if .ZH }}论坛 Markdown{{ else }}Forum Markdown{{ end }}</summary><pre id="md-source">{{ .Markdown }}</pre></details>{{ end }}
</main>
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

func WriteHTML(w io.Writer, report CheckupReport) error {
	if w == nil {
		w = io.Discard
	}
	var mdBuf bytes.Buffer
	_ = WriteMarkdown(&mdBuf, report)
	ctx := htmlRenderContext{
		CheckupReport: report,
		Verdicts:      BuildVerdictItems(report),
		Markdown:      mdBuf.String(),
		ZH:            i18n.Lang() == "zh-CN",
	}
	return htmlTemplate.Execute(w, ctx)
}
