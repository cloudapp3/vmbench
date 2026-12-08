package main

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/toolbin"
)

// ensureFetchTools auto-downloads pinned static builds for every missing
// fetchable tool before a benchmark run, reporting progress on w. It never
// changes exit codes: failures fall back to the preflight hint and pure-Go
// builtin workloads. No-op when disabled or nothing fetchable is missing.
func ensureFetchTools(w io.Writer, missing []string, opts toolbin.EnsureOptions) toolbin.EnsureReport {
	if opts.Disable || toolbin.AutoFetchDisabled() || runtime.GOOS != "linux" {
		return toolbin.EnsureReport{}
	}
	fetchable := toolbin.FetchableNames(missing)
	if len(fetchable) == 0 {
		return toolbin.EnsureReport{}
	}
	fmt.Fprintf(w, "%s\n", i18n.Tf("cli.autofetch.start", map[string]any{"Tools": strings.Join(fetchable, " ")}))
	opts.OnStart = func(tool toolbin.Tool) {
		fmt.Fprintf(w, "%s\n", i18n.Tf("cli.tools.fetching", map[string]any{"Tool": tool.Name, "Version": tool.Version}))
	}
	report := toolbin.Ensure(context.Background(), missing, opts)
	printEnsureReport(w, report)
	return report
}

// printEnsureReport discloses the auto-fetch outcome: one installed line per
// success, one error line per failure, and the fallback notice when anything
// failed.
func printEnsureReport(w io.Writer, report toolbin.EnsureReport) {
	for _, result := range report.Fetched {
		fmt.Fprintf(w, "%s\n", i18n.Tf("cli.autofetch.installed", map[string]any{
			"Tool": result.Tool.Name, "Version": result.Version,
			"Bytes": formatBytesAmount(uint64(result.Bytes)), "Path": result.Path,
		}))
	}
	for _, failure := range report.Failures {
		fmt.Fprintf(w, "%s\n", i18n.Tf("cli.tools.fetchFail", map[string]any{"Tool": failure.Tool, "Err": failure.Err.Error()}))
	}
	if len(report.Failures) > 0 {
		fmt.Fprintf(w, "%s\n", i18n.T("cli.autofetch.fallback"))
	}
}
