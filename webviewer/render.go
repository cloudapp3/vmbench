package webviewer

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/internal/termui"
)

type landingViewData struct {
	PublicBase string
	VPSHubURL  string
	IPHubURL   string
	MainURL    string
}

type webHWItem struct {
	Name    string
	Metric  string
	Latency string
	Tier    string
	Tone    string
	Pct     int
}

type webRouteItem struct {
	Target     string
	Line       string
	Confidence string
	Tone       string
}

type webSpeedItem struct {
	Group   string
	Region  string
	Node    string
	DL      string
	UL      string
	Latency string
	Pct     int
}

type webDBItem struct {
	DB      string
	Score   string
	Usage   string
	Factors string
	Country string
}

type webProvRow struct {
	Name   string
	CT     string
	CTTone string
	CU     string
	CUTone string
	CM     string
	CMTone string
}

type webMediaItem struct {
	Name   string
	Region string
	Badge  string
	Tone   string
}

type reportCardViewData struct {
	ID         string
	KindLabel  string
	CreatedUTC string
	Digest     string
	Markdown   string
	RawMDURL   string
	HasJSON    bool
	RawJSONURL string
	ASNLink    string
	ASNLabel   string
	VPSHubURL  string
	IPHubURL   string
	MainURL    string
	InstallCmd string

	// Rich visual dashboard fields when structured CheckupReport JSON is stored
	HasVisual  bool
	Verdicts   []checkup.VerdictItem
	HWItems    []webHWItem
	RouteItems []webRouteItem
	SpeedItems []webSpeedItem
	DBItems    []webDBItem
	ProvBrief  string
	ProvRows   []webProvRow
	MediaItems []webMediaItem
}

var landingTmpl = template.Must(template.New("landing").Parse(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>vmbench — VPS 测评报告与一键测评</title>
<style>
  :root { color-scheme: light dark; --bg: #1e1f29; --surface: #282a36; --surface2: #343746; --border: #44475a; --fg: #f8f8f2; --muted: #9aa5ce; --primary: #bd93f9; --accent: #8be9fd; }
  @media (prefers-color-scheme: light) {
    :root:not([data-theme]) { color-scheme: light; --bg: #f6f7fb; --surface: #ffffff; --surface2: #eef1f7; --border: #dfe3ec; --fg: #1e2030; --muted: #5c637a; --primary: #6c4ad9; --accent: #00667a; }
  }
  :root[data-theme="dark"] { color-scheme: dark; }
  [data-theme="light"] { color-scheme: light; --bg: #f6f7fb; --surface: #ffffff; --surface2: #eef1f7; --border: #dfe3ec; --fg: #1e2030; --muted: #5c637a; --primary: #6c4ad9; --accent: #00667a; }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, sans-serif; background: var(--bg); color: var(--fg); line-height: 1.6; }
  .wrap { max-width: 920px; margin: 0 auto; padding: 48px 20px; }
  .top { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  h1 { font-size: 28px; font-weight: 700; margin: 0 0 6px; letter-spacing: -0.02em; }
  .sub { color: var(--muted); margin: 0 0 28px; font-size: 15px; }
  .btn { cursor: pointer; font-size: 12.5px; font-weight: 600; padding: 6px 12px; border-radius: 8px; border: 1px solid var(--border); background: var(--surface2); color: var(--fg); }
  .card { background: var(--surface); border: 1px solid var(--border); border-radius: 12px; padding: 20px 24px; margin-bottom: 18px; }
  pre { margin: 10px 0 0; padding: 14px 16px; background: var(--surface2); border: 1px solid var(--border); border-radius: 8px; overflow-x: auto; font-family: "JetBrains Mono", ui-monospace, monospace; font-size: 13px; color: var(--accent); }
  .links { display: flex; flex-wrap: wrap; gap: 12px; margin-top: 24px; }
  .links a { text-decoration: none; color: var(--primary); font-weight: 600; border: 1px solid var(--border); border-radius: 8px; background: var(--surface); padding: 9px 15px; font-size: 13.5px; }
  .links a:hover { border-color: var(--primary); }
</style>
</head>
<body>
<div class="wrap">
  <div class="top">
    <h1>vmbench</h1>
    <button type="button" class="btn" id="theme-toggle-btn">切换明暗主题</button>
  </div>
  <p class="sub">VPS 硬件算力、超售诊断、三网回程、China 三网大包延迟、国际互连与多库 IP 纯净度一键测评</p>
  <div class="card">
    <strong>1. 一键安装</strong>
    <pre>curl -fsSL {{.PublicBase}}/sh | bash</pre>
  </div>
  <div class="card">
    <strong>2. 完整测评并生成可视化分享页</strong>
    <pre>vmbench --preset full --share</pre>
  </div>
  <div class="links">
    <a href="{{.VPSHubURL}}" target="_blank" rel="noopener">VPSHub 机型比价库</a>
    <a href="{{.IPHubURL}}" target="_blank" rel="noopener">IP / ASN / RIR 路由查询</a>
    <a href="{{.MainURL}}" target="_blank" rel="noopener">VPSMarket 评测主站</a>
    <a href="https://github.com/cloudapp3/vmbench" target="_blank" rel="noopener">GitHub 源码</a>
  </div>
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
})();
</script>
</body>
</html>`))

var reportCardTmpl = template.Must(template.New("card").Parse(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>vmbench 测评报告 #{{.ID}}</title>
<meta name="description" content="{{if .Digest}}{{.Digest}}{{else}}vmbench VPS 实测测评报告 #{{.ID}}{{end}}">
<style>
  :root {
  color-scheme: light dark;
    --bg: #1e1f29; --surface: #282a36; --surface2: #343746; --border: #44475a;
    --fg: #f8f8f2; --muted: #9aa5ce; --accent: #8be9fd; --primary: #bd93f9;
    --good: #50fa7b; --good-bg: rgba(80,250,123,0.14);
    --warn: #f1fa8c; --warn-bg: rgba(241,250,140,0.14);
    --bad: #ff5555; --bad-bg: rgba(255,85,85,0.16);
  }
  @media (prefers-color-scheme: light) {
    :root:not([data-theme]) {
      color-scheme: light;
      --bg: #f6f7fb; --surface: #ffffff; --surface2: #eef1f7; --border: #dfe3ec;
      --fg: #1e2030; --muted: #5c637a; --accent: #00667a; --primary: #6c4ad9;
      --good: #15803d; --good-bg: #dcfce7;
      --warn: #a16207; --warn-bg: #fef9c3;
      --bad: #b91c1c; --bad-bg: #fee2e2;
    }
  }
  :root[data-theme="dark"] { color-scheme: dark; }
  [data-theme="light"] {
    color-scheme: light;
    --bg: #f6f7fb; --surface: #ffffff; --surface2: #eef1f7; --border: #dfe3ec;
    --fg: #1e2030; --muted: #5c637a; --accent: #00667a; --primary: #6c4ad9;
    --good: #15803d; --good-bg: #dcfce7;
    --warn: #a16207; --warn-bg: #fef9c3;
    --bad: #b91c1c; --bad-bg: #fee2e2;
  }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Inter, system-ui, sans-serif; background: var(--bg); color: var(--fg); line-height: 1.55; font-variant-numeric: tabular-nums; }
  .shell { max-width: 1180px; margin: 0 auto; padding: 28px 18px 56px; }
  .topbar { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 12px; padding-bottom: 18px; border-bottom: 1px solid var(--border); }
  .brand { font-size: 22px; font-weight: 700; letter-spacing: -0.01em; }
  .meta { color: var(--muted); font-size: 13px; margin-top: 2px; }
  .toolbar { display: flex; flex-wrap: wrap; gap: 8px; }
  button, .btn { cursor: pointer; font-size: 12.5px; font-weight: 600; padding: 7px 13px; border-radius: 8px; border: 1px solid var(--border); background: var(--surface2); color: var(--fg); text-decoration: none; display: inline-flex; align-items: center; gap: 6px; transition: border-color .15s; }
  button.primary { background: var(--primary); color: #16161e; border-color: var(--primary); }
  [data-theme="light"] button.primary { color: #ffffff; }
  @media (prefers-color-scheme: light) { :root:not([data-theme]) button.primary { color: #ffffff; } }
  button:hover, .btn:hover { border-color: var(--primary); }
  .verdict-card { margin: 18px 0; background: var(--surface); border: 1px solid var(--border); border-radius: 12px; padding: 16px 18px; display: grid; gap: 6px; }
  .verdict-row { display: grid; grid-template-columns: 96px 1fr; gap: 12px; padding: 7px 10px; background: var(--surface2); border-radius: 8px; align-items: center; font-size: 13.5px; }
  .v-label { color: var(--muted); font-weight: 600; font-size: 12.5px; }
  .pill { display: inline-block; padding: 2px 8px; border-radius: 999px; font-size: 11.5px; font-weight: 700; }
  .pill.good { color: var(--good); background: var(--good-bg); }
  .pill.warn { color: var(--warn); background: var(--warn-bg); }
  .pill.bad { color: var(--bad); background: var(--bad-bg); }
  .pill.muted { color: var(--muted); background: var(--surface2); }
  .grid-2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 480px), 1fr)); gap: 16px; margin-bottom: 16px; }
  .panel { min-inline-size: 0; background: var(--surface); border: 1px solid var(--border); border-radius: 12px; padding: 16px 18px; margin-bottom: 16px; }
  .grid-2 > .panel { margin-bottom: 0; }
  .panel h2 { margin: 0 0 12px; font-size: 15.5px; font-weight: 650; color: var(--primary); display: flex; justify-content: space-between; align-items: center; gap: 8px; }
  .table-wrapper { max-inline-size: 100%; overflow: auto; }
  .verdict-row, .cmd-strip { overflow-wrap: anywhere; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th { text-align: left; color: var(--muted); background: var(--surface2); font-weight: 600; font-size: 11px; text-transform: uppercase; padding: 7px 8px; border-bottom: 1px solid var(--border); }
  td { padding: 7px 8px; border-bottom: 1px solid var(--border); }
  tr:last-child td { border-bottom: none; }
  td.lat-good { color: var(--good); font-weight: 600; }
  td.lat-warn { color: var(--warn); font-weight: 600; }
  td.lat-bad { color: var(--bad); font-weight: 600; }
  td.lat-muted { color: var(--muted); }
  .bar-track { width: 72px; height: 7px; background: var(--surface2); border: 1px solid var(--border); border-radius: 999px; overflow: hidden; display: inline-block; vertical-align: middle; margin-right: 6px; }
  .bar-fill { display: block; height: 100%; background: var(--good); border-radius: 999px; }
  .bar-fill.warn { background: var(--warn); }
  .bar-fill.bad { background: var(--bad); }
  .media-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, max(205px, calc((100% - 16px) / 3))), 1fr)); gap: 8px; }
  .media-chip { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 7px 11px; background: var(--surface2); border: 1px solid var(--border); border-radius: 8px; font-size: 13px; }
  .media-name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  details.md-fold { margin-top: 16px; background: var(--surface); border: 1px solid var(--border); border-radius: 12px; padding: 12px 16px; }
  details.md-fold summary { cursor: pointer; font-weight: 600; font-size: 13.5px; color: var(--muted); }
  .paste-box { margin: 12px 0 0; background: var(--surface2); border: 1px solid var(--border); border-radius: 8px; padding: 16px; overflow-x: auto; font-family: "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; white-space: pre; line-height: 1.5; }
  .eco-bar { margin-top: 20px; display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr)); gap: 12px; }
  .eco-card { background: var(--surface); border: 1px solid var(--border); border-radius: 10px; padding: 14px 16px; text-decoration: none; color: var(--fg); display: block; }
  .eco-card:hover { border-color: var(--primary); }
  .eco-title { font-size: 14px; font-weight: 650; color: var(--primary); margin-bottom: 4px; }
  .eco-desc { font-size: 12px; color: var(--muted); }
  .cmd-strip { margin-top: 18px; padding: 12px 16px; background: var(--surface); border: 1px solid var(--border); border-radius: 10px; display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 10px; font-family: "JetBrains Mono", ui-monospace, monospace; font-size: 12px; color: var(--muted); }
  code { color: var(--accent); font-family: "JetBrains Mono", ui-monospace, monospace; }
</style>
</head>
<body>
<div class="shell">
  <div class="topbar">
    <div>
      <div class="brand">vmbench 机器测评报告 #{{.ID}}</div>
      <div class="meta">{{.KindLabel}} · {{.CreatedUTC}} · 公网 IP 与主机名已自动脱敏</div>
    </div>
    <div class="toolbar">
      <button class="primary" id="copy-md-btn" type="button">复制论坛 Markdown</button>
      <a class="btn" href="{{.RawMDURL}}" target="_blank" rel="noopener">下载 .md</a>
      {{if .HasJSON}}<a class="btn" href="{{.RawJSONURL}}" target="_blank" rel="noopener">原始 .json</a>{{end}}
      <button class="btn" id="theme-toggle-btn" type="button">切换明暗</button>
    </div>
  </div>

  {{if .Verdicts}}
  <div class="verdict-card">
    {{range .Verdicts}}
    <div class="verdict-row">
      <span class="v-label">{{.Label}}</span>
      <span>{{if ne .Tone "neutral"}}<span class="pill {{.Tone}}">●</span> {{end}}{{.Text}}</span>
    </div>
    {{end}}
  </div>
  {{else if .Digest}}
  <div class="verdict-card">{{.Digest}}</div>
  {{end}}

  {{if .HasVisual}}
  <div class="grid-2">
    {{if .HWItems}}
    <div class="panel">
      <h2 id="hardware-panel">硬件算力与磁盘 I/O</h2>
      <div class="table-wrapper" role="region" aria-labelledby="hardware-panel" tabindex="0">
      <table>
        <thead><tr><th scope="col">项目</th><th scope="col">实测值</th><th scope="col">延迟</th><th scope="col">水准参考</th></tr></thead>
        <tbody>
          {{range .HWItems}}
          <tr>
            <th scope="row">{{.Name}}</th>
            <td><strong>{{.Metric}}</strong></td>
            <td>{{.Latency}}</td>
            <td>{{if .Tier}}<span class="bar-track" aria-hidden="true"><span class="bar-fill {{.Tone}}" style="width:{{.Pct}}%"></span></span><span class="pill {{.Tone}}">{{.Tier}}</span>{{else}}—{{end}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
      </div>
    </div>
    {{end}}

    {{if .DBItems}}
    <div class="panel">
      <h2 id="risk-panel">多库风控与用途核验</h2>
      <div class="table-wrapper" role="region" aria-labelledby="risk-panel" tabindex="0">
      <table>
        <thead><tr><th scope="col">数据源</th><th scope="col">结论 / 评分</th><th scope="col">用途 (ASN/主体)</th><th scope="col">风险标记</th></tr></thead>
        <tbody>
          {{range .DBItems}}
          <tr>
            <th scope="row">{{.DB}}</th>
            <td>{{.Score}}</td>
            <td>{{.Usage}}</td>
            <td>{{.Factors}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
      </div>
    </div>
    {{end}}

    {{if .SpeedItems}}
    <div class="panel">
      <h2 id="speed-panel">国内与海外测速</h2>
      <div class="table-wrapper" role="region" aria-labelledby="speed-panel" tabindex="0">
      <table>
        <thead><tr><th scope="col">区域</th><th scope="col">节点</th><th scope="col">实测带宽</th><th scope="col">延迟</th></tr></thead>
        <tbody>
          {{range .SpeedItems}}
          <tr>
            <th scope="row">{{.Region}}</th>
            <td>{{.Node}}</td>
            <td>{{if .Pct}}<span class="bar-track" aria-hidden="true"><span class="bar-fill good" style="width:{{.Pct}}%"></span></span>{{end}}<strong>{{.DL}}</strong></td>
            <td>{{.Latency}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
      </div>
    </div>
    {{end}}

    {{if .RouteItems}}
    <div class="panel">
      <h2 id="route-panel">三网回程路由</h2>
      <div class="table-wrapper" role="region" aria-labelledby="route-panel" tabindex="0">
      <table>
        <thead><tr><th scope="col">目标</th><th scope="col">回程线路</th><th scope="col">骨干核验</th></tr></thead>
        <tbody>
          {{range .RouteItems}}
          <tr>
            <th scope="row">{{.Target}}</th>
            <td><span class="pill {{.Tone}}">{{.Line}}</span></td>
            <td>{{.Confidence}}</td>
          </tr>
          {{end}}
        </tbody>
      </table>
      </div>
    </div>
    {{end}}
  </div>

  {{if or .ProvBrief .ProvRows}}
  <div class="panel">
    <h2 id="province-panel"><span>China三网大包回程延迟</span>{{if .ProvBrief}}<span style="font-size:12.5px;color:var(--muted);font-weight:500">均值：{{.ProvBrief}}</span>{{end}}</h2>
    {{if .ProvRows}}
    <div class="table-wrapper" role="region" aria-labelledby="province-panel" tabindex="0">
      <table>
        <thead><tr><th scope="col">省份</th><th scope="col">电信</th><th scope="col">联通</th><th scope="col">移动</th></tr></thead>
        <tbody>
          {{range .ProvRows}}
          <tr><th scope="row">{{.Name}}</th><td class="{{.CTTone}}">{{.CT}}</td><td class="{{.CUTone}}">{{.CU}}</td><td class="{{.CMTone}}">{{.CM}}</td></tr>
          {{end}}
        </tbody>
      </table>
    </div>
    {{else}}
    <p>各运营商已测节点均值：{{.ProvBrief}}</p>
    {{end}}
  </div>
  {{end}}

  {{if .MediaItems}}
  <div class="panel">
    <h2>流媒体与 AI 服务解锁</h2>
    <div class="media-grid">
      {{range .MediaItems}}
      <div class="media-chip">
        <span class="media-name">{{.Name}}</span>
        <span>{{if .Region}}<code>{{.Region}}</code> {{end}}<span class="pill {{.Tone}}">{{.Badge}}</span></span>
      </div>
      {{end}}
    </div>
  </div>
  {{end}}

  <details class="md-fold">
    <summary>展开完整纯文本报告 / 原始数据折叠帖 (点击上方按钮可直接复制论坛 Markdown)</summary>
    <pre class="paste-box" id="md-source">{{.Markdown}}</pre>
  </details>
  {{else}}
  <pre class="paste-box" id="md-source" style="margin-top:18px">{{.Markdown}}</pre>
  {{end}}

  <div class="eco-bar">
    {{if .ASNLink}}
    <a class="eco-card" href="{{.ASNLink}}" target="_blank" rel="noopener">
      <div class="eco-title">{{.ASNLabel}} 路由与 RIR 归属详情 →</div>
      <div class="eco-desc">在 IP-VPSMarket 查看该自治域上游、IXP 互联与宣告前缀</div>
    </a>
    {{else}}
    <a class="eco-card" href="{{.IPHubURL}}" target="_blank" rel="noopener">
      <div class="eco-title">IP / ASN / RIR 归属查询 →</div>
      <div class="eco-desc">在 IP-VPSMarket 核验原生 IP、广播 IP 与 BGP 对等关系</div>
    </a>
    {{end}}
    <a class="eco-card" href="{{.VPSHubURL}}" target="_blank" rel="noopener">
      <div class="eco-title">同线路 / 同地区 VPS 横向比价 →</div>
      <div class="eco-desc">在 VPSHub 检索实测跑分库与在售套餐价格对比</div>
    </a>
    <a class="eco-card" href="{{.MainURL}}" target="_blank" rel="noopener">
      <div class="eco-title">VPSMarket 优惠与线路评测 →</div>
      <div class="eco-desc">查看近期高性价比 VPS 补货、三网回程实测与选购参考</div>
    </a>
  </div>

  <div class="cmd-strip">
    <span>一键测测你的机器: <code>{{.InstallCmd}}</code></span>
    <a href="https://github.com/cloudapp3/vmbench" style="color:var(--accent);text-decoration:none" target="_blank" rel="noopener">cloudapp3/vmbench (MIT)</a>
  </div>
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
  var btn = document.getElementById('copy-md-btn');
  var src = document.getElementById('md-source');
  if (btn && src) {
    btn.addEventListener('click', function(){
      var text = src.textContent || '';
      function showMarkdown() {
        var details = src.closest('details');
        if (details) details.open = true;
        src.scrollIntoView({block: 'nearest'});
      }
      if (!navigator.clipboard) {
        showMarkdown();
        return;
      }
      navigator.clipboard.writeText(text).then(function(){
        btn.textContent = '已复制论坛 Markdown';
        setTimeout(function(){ btn.textContent = '复制论坛 Markdown'; }, 2000);
      }, showMarkdown);
    });
  }
})();
</script>
</body>
</html>`))

func (s *Server) handleLanding(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = landingTmpl.Execute(w, landingViewData{
		PublicBase: s.publicURL(r),
		VPSHubURL:  s.cfg.VPSHubURL,
		IPHubURL:   s.cfg.IPHubURL,
		MainURL:    s.cfg.MainSiteURL,
	})
}

func fmtWebProvCell(c *netio.ProvinceCellResult) (string, string) {
	if c == nil || c.Status != "ok" {
		return "-", "lat-muted"
	}
	txt := fmt.Sprintf("%.1f ms", c.AvgLatencyMs)
	if c.PacketLoss > 0.5 {
		txt = fmt.Sprintf("%.1f ms (%.0f%%)", c.AvgLatencyMs, c.PacketLoss)
	}
	if c.PacketLoss > 0.5 || c.AvgLatencyMs >= 160 {
		return txt, "lat-bad"
	}
	if c.AvgLatencyMs >= 80 {
		return txt, "lat-warn"
	}
	return txt, "lat-good"
}

func populateVisualDashboard(data *reportCardViewData, rawJSON []byte) {
	if len(rawJSON) == 0 {
		return
	}
	var rep checkup.CheckupReport
	if err := json.Unmarshal(rawJSON, &rep); err != nil || rep.ReportKind != "checkup" {
		return
	}
	data.Verdicts = checkup.BuildVerdictItemsForLanguage(rep, "zh-CN")
	if rep.Hardware.Report != nil {
		for _, w := range rep.Hardware.Report.Results.Workloads {
			if w.Result == nil || w.Result.Error != "" {
				continue
			}
			var pct int
			var tierLabel, tone string
			if tier, ok := termui.AssessWorkload(w.Name, w.Result.ThroughputPerSec, w.Result.ThroughputUnit, true); ok {
				pct = int(tier.Ratio * 100)
				tierLabel = tier.Label
				tone = tier.Tone
			}
			lat := "-"
			if w.Result.AvgNSPerAccess > 0 {
				lat = termui.FormatLatencyNS(w.Result.AvgNSPerAccess)
			}
			data.HWItems = append(data.HWItems, webHWItem{
				Name:    w.Name,
				Metric:  termui.FormatThroughputHuman(w.Result.ThroughputPerSec, w.Result.ThroughputUnit),
				Latency: lat,
				Tier:    tierLabel,
				Tone:    tone,
				Pct:     pct,
			})
		}
	}

	if rep.IPQuality.Result != nil {
		for _, db := range rep.IPQuality.Result.Databases {
			if db.Database == "PeeringDB" && db.Status == "not_listed" {
				continue
			}
			score := db.Score
			if score == "" {
				score = db.Status
			}
			usage := "-"
			if db.ASNType != "" || db.CompanyType != "" {
				usage = strings.Trim(db.ASNType+"/"+db.CompanyType, "/")
			}
			var flags []string
			if db.Proxy != nil && *db.Proxy {
				flags = append(flags, "代理")
			}
			if db.VPN != nil && *db.VPN {
				flags = append(flags, "VPN")
			}
			if db.Tor != nil && *db.Tor {
				flags = append(flags, "Tor")
			}
			if db.Hosting != nil && *db.Hosting {
				flags = append(flags, "机房")
			}
			if db.Abuser != nil && *db.Abuser {
				flags = append(flags, "滥用")
			}
			fac := "—"
			if db.Status == "ok" && (db.Proxy != nil || db.VPN != nil || db.Tor != nil || db.Hosting != nil || db.Abuser != nil) {
				fac = "无异常标记"
			}
			if len(flags) > 0 {
				fac = strings.Join(flags, ", ")
			}
			data.DBItems = append(data.DBItems, webDBItem{
				DB:      db.Database,
				Score:   score,
				Usage:   usage,
				Factors: fac,
				Country: db.CountryCode,
			})
		}
	}

	if rep.Speed.Result != nil {
		for _, p := range rep.Speed.Result.Providers {
			if p.Status != "ok" || (p.DownloadMbps <= 0 && p.UploadMbps <= 0) {
				continue
			}
			reg := p.Region
			if reg == "" {
				reg = p.ProviderLabel
			}
			dl := termui.FormatBandwidthMbps(p.DownloadMbps)
			if p.DownloadMbps <= 0 && p.UploadMbps > 0 {
				dl = "↑ " + termui.FormatBandwidthMbps(p.UploadMbps)
			}
			lat := "-"
			if p.LatencyMs > 0 {
				lat = fmt.Sprintf("%.1f ms", p.LatencyMs)
			}
			pct := int((p.DownloadMbps / 1000.0) * 100)
			if pct < 8 && p.DownloadMbps > 0 {
				pct = 8
			}
			if pct > 100 {
				pct = 100
			}
			data.SpeedItems = append(data.SpeedItems, webSpeedItem{
				Region:  reg,
				Node:    p.Node,
				DL:      dl,
				Latency: lat,
				Pct:     pct,
			})
		}
	}

	for _, rt := range rep.Route.Results {
		tone := "warn"
		switch checkup.RouteLineTone(rt) {
		case "ok":
			tone = "good"
		case "muted":
			tone = "muted"
		case "err":
			tone = "bad"
		}
		conf := "-"
		if rt.Classification != nil {
			conf = rt.Classification.Confidence
		}
		data.RouteItems = append(data.RouteItems, webRouteItem{
			Target:     rt.Target.Name,
			Line:       checkup.RouteLineText(rt),
			Confidence: conf,
			Tone:       tone,
		})
	}

	if mat := rep.Ping.ProvinceMatrix; mat != nil {
		var averages []string
		for _, carrier := range []struct{ id, name string }{{"ct", "电信"}, {"cu", "联通"}, {"cm", "移动"}} {
			if ms, ok := mat.CarrierAvgMs[carrier.id]; ok && ms > 0 {
				averages = append(averages, fmt.Sprintf("%s %.0f ms", carrier.name, ms))
			}
		}
		data.ProvBrief = strings.Join(averages, " · ")
		for _, row := range mat.Rows {
			name := row.NameZH
			if name == "" {
				name = row.Code
			}
			ct, ctTone := fmtWebProvCell(row.CT)
			cu, cuTone := fmtWebProvCell(row.CU)
			cm, cmTone := fmtWebProvCell(row.CM)
			data.ProvRows = append(data.ProvRows, webProvRow{
				Name: name, CT: ct, CTTone: ctTone, CU: cu, CUTone: cuTone, CM: cm, CMTone: cmTone,
			})
		}
	}

	if rep.Media.Result != nil {
		for _, item := range rep.Media.Result.Items {
			name := item.Title
			if name == "" {
				name = item.ID
			}
			badge, tone := "未知", "muted"
			st := strings.ToLower(strings.TrimSpace(item.Status))
			if strings.EqualFold(strings.TrimSpace(item.Message), "timeout") && st == "blocked" {
				st = "timeout"
			}
			if item.RawStatus == "Restricted" && st == "available" {
				st = "restricted"
			}
			switch st {
			case "available":
				badge, tone = "解锁", "good"
			case "restricted":
				badge, tone = "仅自制", "warn"
			case "blocked":
				badge, tone = "未解锁", "bad"
			case "timeout":
				badge, tone = "超时", "muted"
			}
			data.MediaItems = append(data.MediaItems, webMediaItem{
				Name:   name,
				Region: strings.ToUpper(strings.TrimSpace(item.Region)),
				Badge:  badge,
				Tone:   tone,
			})
		}
	}

	data.HasVisual = len(data.HWItems) > 0 || len(data.DBItems) > 0 || len(data.SpeedItems) > 0 || len(data.RouteItems) > 0 || data.ProvBrief != "" || len(data.ProvRows) > 0 || len(data.MediaItems) > 0
}

func (s *Server) renderReportCardHTML(w http.ResponseWriter, r *http.Request, item StoredItem) {
	base := s.publicURL(r)
	asnLink := ""
	asnLabel := ""
	if item.PrimaryASN > 0 {
		asnLabel = fmt.Sprintf("AS%d", item.PrimaryASN)
		asnLink = fmt.Sprintf("%s/asn/AS%d", strings.TrimSuffix(s.cfg.IPHubURL, "/"), item.PrimaryASN)
	}
	vpsHubURL := strings.TrimSuffix(s.cfg.VPSHubURL, "/")
	kindLabel := "综合测评"
	if item.Kind == "run" {
		kindLabel = "硬件基准"
	}

	viewData := reportCardViewData{
		ID:         item.ID,
		KindLabel:  kindLabel,
		CreatedUTC: item.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		Digest:     item.Digest,
		Markdown:   item.Markdown,
		RawMDURL:   base + "/r/" + item.ID + ".md",
		HasJSON:    len(item.ReportJSON) > 0,
		RawJSONURL: base + "/r/" + item.ID + ".json",
		ASNLink:    asnLink,
		ASNLabel:   asnLabel,
		VPSHubURL:  vpsHubURL,
		IPHubURL:   s.cfg.IPHubURL,
		MainURL:    s.cfg.MainSiteURL,
		InstallCmd: fmt.Sprintf("curl -fsSL %s/sh | bash && vmbench --preset full --share", base),
	}
	populateVisualDashboard(&viewData, item.ReportJSON)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = reportCardTmpl.Execute(w, viewData)
}
