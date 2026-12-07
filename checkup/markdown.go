package checkup

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/i18n"
)

// MarkdownOptions selects markdown projection variants.
type MarkdownOptions struct {
	MediaFull bool
}

// WriteMarkdown writes a forum-pasteable markdown summary of a checkup run:
// clean summary box on top, one heading per enabled section, and folded media.
func WriteMarkdown(w io.Writer, report CheckupReport) error {
	return WriteMarkdownWithOptions(w, report, MarkdownOptions{})
}

func WriteMarkdownWithOptions(w io.Writer, report CheckupReport, opts MarkdownOptions) error {
	if w == nil {
		w = io.Discard
	}
	if _, err := fmt.Fprintf(w, "# %s\n\n", i18n.Tf("report.markdown.checkupTitle", map[string]any{"Version": defaultText(report.App.Version, "unknown")})); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "> %s\n\n", checkupMetaLine(report)); err != nil {
		return err
	}

	// Render the clean 5-line plain-language Verdict Summary Box right at the top!
	if items := BuildVerdictItems(report); len(items) > 0 {
		if _, err := fmt.Fprintln(w, "```"); err != nil {
			return err
		}
		if err := writeHumanSummaryCard(w, report); err != nil {
			return err
		}
		if _, err := fmt.Fprint(w, "```\n\n"); err != nil {
			return err
		}
	} else if digest := strings.TrimSpace(OneLineDigest(report)); digest != "" {
		if _, err := fmt.Fprintf(w, "**%s**\n\n", digest); err != nil {
			return err
		}
	}

	if report.Hardware.Enabled {
		if err := writeMarkdownSection(w, SectionHardware, func(w io.Writer) error {
			return writeHardwareBody(w, report.Hardware)
		}); err != nil {
			return err
		}
	}
	if report.NetworkInfo.Enabled {
		if err := writeMarkdownSection(w, SectionNetworkInfo, func(w io.Writer) error {
			return writeNetworkInfoBody(w, report.NetworkInfo)
		}); err != nil {
			return err
		}
	}
	if report.Route.Enabled {
		if err := writeMarkdownSection(w, SectionRoute, func(w io.Writer) error {
			return writeRouteBody(w, report.Route)
		}); err != nil {
			return err
		}
	}
	if report.Ping.Enabled {
		if err := writeMarkdownSection(w, SectionPing, func(w io.Writer) error {
			return writePingBody(w, report.Ping)
		}); err != nil {
			return err
		}
	}
	if report.Speed.Enabled {
		if err := writeMarkdownSection(w, SectionSpeed, func(w io.Writer) error {
			return writeSpeedBody(w, report.Speed)
		}); err != nil {
			return err
		}
	}
	if report.IPQuality.Enabled {
		if err := writeMarkdownSection(w, SectionIPQuality, func(w io.Writer) error {
			return writeIPQualityBody(w, report.IPQuality)
		}); err != nil {
			return err
		}
	}
	if report.Reachability.Enabled {
		if err := writeMarkdownSection(w, SectionReachability, func(w io.Writer) error {
			return writeReachabilityBody(w, report.Reachability)
		}); err != nil {
			return err
		}
	}
	if report.Mail.Enabled {
		if err := writeMarkdownSection(w, SectionMail, func(w io.Writer) error {
			return writeMailBody(w, report.Mail)
		}); err != nil {
			return err
		}
	}
	if report.Media.Enabled {
		mediaBody := writeMediaFoldBody
		if opts.MediaFull {
			mediaBody = writeMediaBody
		}
		if err := writeMarkdownSection(w, SectionMedia, func(w io.Writer) error {
			return mediaBody(w, report.Media)
		}); err != nil {
			return err
		}
	}

	if len(report.Warnings) > 0 {
		if _, err := fmt.Fprintf(w, "\n## %s\n\n", i18n.T("report.checkup.warnings")); err != nil {
			return err
		}
		for _, warning := range report.Warnings {
			if _, err := fmt.Fprintf(w, "- %s\n", strings.TrimSpace(warning)); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeMarkdownSection(w io.Writer, id SectionID, body func(io.Writer) error) error {
	if _, err := fmt.Fprintf(w, "## %s\n\n", i18n.SectionLabel(string(id))); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "```"); err != nil {
		return err
	}
	if err := body(w); err != nil {
		return err
	}
	_, err := fmt.Fprint(w, "```\n\n")
	return err
}

func checkupMetaLine(report CheckupReport) string {
	parts := []string{
		fmt.Sprintf("%s: %s", i18n.T("report.checkup.status"), defaultText(report.Status, "unknown")),
	}
	if preset := strings.TrimSpace(report.Config.Preset); preset != "" {
		parts = append(parts, fmt.Sprintf("%s: %s", i18n.T("report.checkup.preset"), preset))
	}
	version := defaultText(report.App.Version, "unknown")
	if commit := strings.TrimSpace(report.App.Commit); commit != "" && commit != "none" {
		version += " (" + commit + ")"
	}
	parts = append(parts, "vmbench "+version)
	if !report.StartedAt.IsZero() {
		parts = append(parts, report.StartedAt.UTC().Format(time.RFC3339))
	}
	if report.DurationMS > 0 {
		dur := (time.Duration(report.DurationMS) * time.Millisecond).Round(time.Second)
		parts = append(parts, i18n.Tf("report.markdown.duration", map[string]any{"Duration": dur.String()}))
	}
	if src := strings.TrimSpace(report.Config.CatalogSource); src != "" {
		cat := src
		if rev := strings.TrimSpace(report.Config.CatalogRevision); rev != "" {
			cat += "@" + rev
		}
		parts = append(parts, "catalog "+cat)
	}
	return strings.Join(parts, " · ")
}

func writeMediaFoldBody(w io.Writer, section MediaSection) error {
	if err := writeSectionStateIfAbnormal(w, section.SectionState); err != nil {
		return err
	}
	if section.Result == nil {
		return nil
	}
	sum := section.Result.Summary
	if _, err := fmt.Fprintln(w, i18n.Tf("report.markdown.mediaTotals", map[string]any{
		"Available":  sum.Available,
		"Restricted": sum.Restricted,
		"Blocked":    sum.Blocked,
		"Unknown":    sum.Unknown,
	})); err != nil {
		return err
	}

	type regionStat struct {
		region    string
		available int
		total     int
	}
	var order []string
	byRegion := map[string]*regionStat{}
	var exceptions []MediaServiceResult
	for _, item := range section.Result.Items {
		reg := defaultText(item.Region, "other")
		st, ok := byRegion[reg]
		if !ok {
			st = &regionStat{region: reg}
			byRegion[reg] = st
			order = append(order, reg)
		}
		st.total++
		status := mediaItemStatus(item)
		if status == "available" || status == "restricted" {
			st.available++
		}
		if status != "available" {
			exceptions = append(exceptions, item)
		}
	}
	for _, reg := range order {
		st := byRegion[reg]
		if _, err := fmt.Fprintln(w, i18n.Tf("report.markdown.mediaRegion", map[string]any{
			"Region":    st.region,
			"Available": st.available,
			"Total":     st.total,
		})); err != nil {
			return err
		}
	}
	if len(exceptions) > 0 {
		if _, err := fmt.Fprintln(w, i18n.T("report.markdown.mediaExceptions")); err != nil {
			return err
		}
		for _, item := range exceptions {
			line := fmt.Sprintf("  %s [%s] %s", defaultText(item.Title, item.ID), defaultText(item.Region, "-"), mediaItemStatus(item))
			if msg := strings.TrimSpace(item.Message); msg != "" {
				line += " " + msg
			}
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
	}
	return nil
}
