package share

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cloudapp3/vmbench/internal/termui"
)

// ForumSnippets holds ready-to-paste snippets for NodeSeek, HostLoc, and LowEndTalk.
type ForumSnippets struct {
	PrimaryURL       string
	ImageURL         string
	DarkImageURL     string
	NodeSeekMarkdown string
	HostLocBBCode    string
}

// BuildForumSnippets constructs community forum snippets from an UploadReceipt.
func BuildForumSnippets(receipt UploadReceipt, zh bool) ForumSnippets {
	primary := strings.TrimSpace(receipt.URL)
	if zh && strings.TrimSpace(receipt.ZhURL) != "" {
		primary = strings.TrimSpace(receipt.ZhURL)
	}
	img := strings.TrimSpace(receipt.ImageURL)
	darkImg := strings.TrimSpace(receipt.DarkImageURL)
	out := ForumSnippets{
		PrimaryURL:   primary,
		ImageURL:     img,
		DarkImageURL: darkImg,
	}
	if primary != "" && img != "" {
		label := "VPSHub Verified Benchmark"
		if zh {
			label = "VPSHub 真机实测报告"
		}
		out.NodeSeekMarkdown = fmt.Sprintf("[![%s](%s)](%s)", label, img, primary)
		out.HostLocBBCode = fmt.Sprintf("[url=%s][img]%s[/img][/url]", primary, img)
	}
	return out
}

// EncodeOSC52 formats an OSC 52 terminal clipboard escape sequence, wrapping
// in DCS passthrough when inside tmux.
func EncodeOSC52(text string, inTmux bool) string {
	if text == "" {
		return ""
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(text))
	if inTmux {
		return "\x1bPtmux;\x1b\x1b]52;c;" + b64 + "\x07\x1b\\"
	}
	return "\x1b]52;c;" + b64 + "\x07"
}

// TryCopyOSC52 writes an OSC 52 clipboard sequence when ttyFile is an
// interactive character device (e.g. an SSH session).
func TryCopyOSC52(ttyFile *os.File, text string) bool {
	if ttyFile == nil || strings.TrimSpace(text) == "" {
		return false
	}
	if os.Getenv("NO_OSC52") != "" || strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	info, err := ttyFile.Stat()
	if err != nil || (info.Mode()&os.ModeCharDevice) == 0 {
		return false
	}
	seq := EncodeOSC52(text, os.Getenv("TMUX") != "")
	_, wErr := io.WriteString(ttyFile, seq)
	return wErr == nil
}

// WriteShareBox prints a unified rounded forum-ready share summary card at the
// end of `vmbench --share`. When uploaded to a plain pastebin (no ImageURL), it
// prints the single clean URL line.
func WriteShareBox(w io.Writer, receipt UploadReceipt, zh bool, osc52Copied bool) {
	if w == nil {
		return
	}
	st := termui.ForWriter(w)
	snippets := BuildForumSnippets(receipt, zh)
	if snippets.ImageURL == "" {
		if zh {
			fmt.Fprintf(w, "\n%s %s\n", st.Bold("分享链接:"), snippets.PrimaryURL)
		} else {
			fmt.Fprintf(w, "\n%s %s\n", st.Bold("Share URL:"), snippets.PrimaryURL)
		}
		return
	}

	badge := st.Muted("○ LOCAL UPLOAD")
	switch receipt.VerifyTier {
	case "live_verified":
		if zh {
			badge = st.Good("● LIVE VERIFIED (源 IP 与物理指标已核验)")
		} else {
			badge = st.Good("● LIVE VERIFIED (Source IP & Physics Attested)")
		}
	case "anomaly_flagged":
		if zh {
			badge = st.Warn("▲ ANOMALY FLAGGED (指标存疑)")
		} else {
			badge = st.Warn("▲ ANOMALY FLAGGED")
		}
	}

	if zh {
		footer := st.Muted("打开双栏报告页可切换深色卡片或一键复制「摘要表+折叠详情」帖")
		if osc52Copied {
			footer = st.Good("✓ 已通过 SSH (OSC 52) 自动复制 NodeSeek 发帖代码到剪贴板")
		}
		rows := []string{
			fmt.Sprintf("%s %s", st.Bold("验真状态 :"), badge),
			fmt.Sprintf("%s %s", st.Bold("双栏报告 :"), snippets.PrimaryURL),
			fmt.Sprintf("%s %s", st.Bold("高清长图 :"), snippets.ImageURL),
			fmt.Sprintf("%s %s", st.Bold("NodeSeek :"), snippets.NodeSeekMarkdown),
			fmt.Sprintf("%s %s", st.Bold("HostLoc  :"), snippets.HostLocBBCode),
			termui.DividerSentinel,
			footer,
		}
		fmt.Fprintf(w, "\n%s\n", st.RoundedCard("VPSHub 实测报告与论坛一键分享", "", rows, 76))
		return
	}

	footer := st.Muted("Open Report URL for ?theme=dark card & 1-click folded forum post")
	if osc52Copied {
		footer = st.Good("✓ Auto-copied Markdown badge to local clipboard via SSH OSC 52")
	}
	rows := []string{
		fmt.Sprintf("%s %s", st.Bold("Attestation :"), badge),
		fmt.Sprintf("%s %s", st.Bold("Report URL  :"), snippets.PrimaryURL),
		fmt.Sprintf("%s %s", st.Bold("Retina PNG  :"), snippets.ImageURL),
		fmt.Sprintf("%s %s", st.Bold("Markdown    :"), snippets.NodeSeekMarkdown),
		fmt.Sprintf("%s %s", st.Bold("BBCode      :"), snippets.HostLocBBCode),
		termui.DividerSentinel,
		footer,
	}
	fmt.Fprintf(w, "\n%s\n", st.RoundedCard("VPSHub Verified Report & Forum Share", "", rows, 76))
}
