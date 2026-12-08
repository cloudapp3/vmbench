package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	vmbench "github.com/cloudapp3/vmbench"
	"github.com/cloudapp3/vmbench/history"
	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/redact"
	"github.com/cloudapp3/vmbench/share"
)

func readReportInput(path string) ([]byte, error) {
	if path != "-" {
		return os.ReadFile(path)
	}
	return io.ReadAll(os.Stdin)
}

// loadReportOrLast resolves either a single positional report argument
// (file path or "-" stdin) or defaults to the latest history record when no
// positional file is given (or when --last is explicitly set).
func loadReportOrLast(useLast bool, args []string, needArgMsgKey string) ([]byte, int) {
	if useLast && len(args) > 0 {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error.lastConflictsWithPath"))
		return nil, 2
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, i18n.T(needArgMsgKey))
		return nil, 2
	}
	if useLast || len(args) == 0 {
		store, err := history.Open("")
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
			return nil, 1
		}
		records, err := store.Latest(1)
		if err != nil || len(records) == 0 {
			fmt.Fprintln(os.Stderr, i18n.T("cli.error.historyEmptyForLast"))
			return nil, 1
		}
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.notice.usingLatestHistory", map[string]any{"ID": records[0].ID}))
		return records[0].Report, 0
	}
	data, err := readReportInput(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.readingReport", map[string]any{"Path": args[0], "Err": err.Error()}))
		return nil, 1
	}
	return data, 0
}

// executeShareUploadWithReceipt prepares and uploads a raw report JSON payload
// using the configured redaction and provider fallback chain, returning the full
// UploadReceipt (including VPSHub Bench PNG/SVG card URLs and verification tier).
func executeShareUploadWithReceipt(
	ctx context.Context,
	data []byte,
	shareFormat share.Format,
	mode redact.Mode,
	mediaFull bool,
	providerChain []string,
	endpoint string,
	dryRun bool,
	savePayload string,
	hubJSON bool,
	sessionToken string,
	tag string,
) (share.UploadReceipt, int) {
	prepared, err := share.Prepare(data, share.Options{
		Format:    shareFormat,
		Redact:    mode,
		MediaFull: mediaFull,
	})
	if err != nil {
		var tooLarge *share.TooLargeError
		if errors.As(err, &tooLarge) {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.shareTooLarge", map[string]any{
				"Size":  fmt.Sprintf("%.1f KiB", float64(tooLarge.Size)/1024),
				"Limit": fmt.Sprintf("%d KiB", tooLarge.Limit/1024),
			}))
			return share.UploadReceipt{}, 1
		}
		var notReport *share.NotReportError
		if errors.As(err, &notReport) {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
			return share.UploadReceipt{}, 2
		}
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
		return share.UploadReceipt{}, 1
	}

	if !mode.Enabled() {
		fmt.Fprintln(os.Stderr, i18n.T("cli.notice.redactDisabled"))
	}

	if dryRun {
		os.Stdout.Write(prepared.Payload)
		if len(prepared.Payload) > 0 && prepared.Payload[len(prepared.Payload)-1] != '\n' {
			fmt.Println()
		}
		fmt.Fprintf(os.Stdout, "\n---\n%s\n", prepared.Inventory.Summary())
		return share.UploadReceipt{}, 0
	}

	if savePayload != "" {
		if err := writeFile(savePayload, func(w io.Writer) error {
			_, err := w.Write(prepared.Payload)
			return err
		}); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
			return share.UploadReceipt{}, 1
		}
	}

	fmt.Fprintln(os.Stderr, prepared.Inventory.Summary())

	var structured []byte
	if hubJSON && slices.Contains(providerChain, share.ProviderBenchHub) {
		if report, err := share.Prepare(data, share.Options{Format: share.FormatJSON, Redact: mode}); err == nil {
			structured = report.Payload
		}
	}
	receipt, attempts, err := share.UploadWithReceipt(ctx, prepared.Payload, share.UploadOptions{
		Providers:    providerChain,
		Endpoint:     endpoint,
		Client:       shareUploadClient,
		UserAgent:    fmt.Sprintf("vmbench/%s (+https://github.com/cloudapp3/vmbench)", vmbench.Version),
		SessionToken: sessionToken,
		BenchHubJSON: structured,
		Tag:          tag,
	})
	if err != nil {
		for _, attempt := range attempts {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.share.providerFailed", map[string]any{
				"Provider": attempt.Provider,
				"Err":      attempt.Err.Error(),
			}))
		}
		fmt.Fprintf(os.Stderr, "%s\n", i18n.T("cli.share.allFailed"))
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.share.providerHint", map[string]any{"Chain": share.DefaultProviders}))
		fmt.Fprintf(os.Stderr, "%s\n", i18n.T("cli.share.dryRunHint"))
		return share.UploadReceipt{}, 1
	}
	for _, attempt := range attempts {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.share.providerFailed", map[string]any{
			"Provider": attempt.Provider,
			"Err":      attempt.Err.Error(),
		}))
	}
	if receipt.Provider == share.ProviderBenchHub && len(structured) > 0 {
		shareFormat = share.FormatJSON
		prepared.Payload = structured
	}
	fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.share.uploaded", map[string]any{
		"Format":   string(shareFormat),
		"Size":     fmt.Sprintf("%.1f KiB", float64(len(prepared.Payload))/1024),
		"Provider": providerChainName(providerChain, attempts),
	}))
	return receipt, 0
}

// runShare implements `vmbench share [<report.json|->]`: with no file argument
// it automatically shares the latest local history report.
func runShare(args []string) int {
	fs := flag.NewFlagSet("share", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerLangFlag(fs)
	useLast := fs.Bool("last", false, i18n.T("cli.flag.shareLast"))
	format := fs.String("format", "text", i18n.T("cli.flag.shareFormat"))
	redactMode := fs.String("redact", string(redact.Default), i18n.T("cli.flag.redact"))
	media := fs.String("media", "summary", i18n.T("cli.flag.shareMedia"))
	providers := fs.String("provider", share.DefaultProviders, i18n.T("cli.flag.shareProvider"))
	endpoint := fs.String("share-endpoint", "", i18n.T("cli.flag.shareEndpoint"))
	tag := fs.String("tag", "", i18n.T("cli.flag.tag"))
	dryRun := fs.Bool("dry-run", false, i18n.T("cli.flag.shareDryRun"))
	savePayload := fs.String("save-payload", "", i18n.T("cli.flag.savePayload"))
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: vmbench share [<report.json|->] [flags]\n\n"+i18n.T("cli.usage.shareDetail"))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fs.SetOutput(os.Stdout)
			fs.Usage()
			return 0
		}
		fs.SetOutput(os.Stderr)
		fmt.Fprintln(os.Stderr, err)
		fs.Usage()
		return 2
	}

	formatExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "format" {
			formatExplicit = true
		}
	})

	shareFormat, err := share.ParseFormat(*format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
		return 2
	}
	mode, err := redact.Parse(*redactMode)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
		return 2
	}
	mediaFull := false
	switch strings.ToLower(strings.TrimSpace(*media)) {
	case "", "summary":
	case "full":
		mediaFull = true
	default:
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.shareUnknownMedia", map[string]any{"Value": *media}))
		return 2
	}
	providerChain, err := share.ParseProviders(*providers, *endpoint)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.Tf("cli.error.wrap", map[string]any{"Err": err.Error()}))
		return 2
	}

	data, code := loadReportOrLast(*useLast, fs.Args(), "cli.error.shareNeedsReport")
	if code != 0 {
		return code
	}

	receipt, code := executeShareUploadWithReceipt(context.Background(), data, shareFormat, mode,
		mediaFull, providerChain, *endpoint, *dryRun, *savePayload, !formatExplicit && *savePayload == "", "", *tag)
	if code != 0 || *dryRun {
		return code
	}

	snippets := share.BuildForumSnippets(receipt, i18n.Lang() == "zh-CN")
	copyTarget := snippets.NodeSeekMarkdown
	if copyTarget == "" {
		copyTarget = snippets.PrimaryURL
	}
	copied := share.TryCopyOSC52(os.Stderr, copyTarget)
	if snippets.ImageURL != "" {
		share.WriteShareBox(os.Stderr, receipt, i18n.Lang() == "zh-CN", copied)
	}
	fmt.Println(receipt.URL)
	return 0
}

// providerChainName reports which provider actually succeeded: the last one
// attempted (fallback skips are recorded in attempts).
func providerChainName(chain []string, attempts []share.Attempt) string {
	if len(attempts) == 0 {
		return chain[0]
	}
	if len(attempts) >= len(chain) {
		return chain[len(chain)-1]
	}
	return chain[len(attempts)]
}

// shareUploadClient overrides the upload http client for tests (pointing it
// at a local TLS server); nil keeps share.Upload's default 30s client.
var shareUploadClient *http.Client
