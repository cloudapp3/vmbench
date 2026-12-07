package netio

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// icmpEchoCount mirrors the TCP probe count so fallback rows report the
	// same sent volume as pure TCP rows.
	icmpEchoCount = pingProbes
	// icmpEchoFastInterval uses the 0.2s unprivileged Linux/macOS minimum
	// interval so 10 echo probes finish in ~2s instead of 10-13s.
	icmpEchoFastInterval = "0.2"
	// icmpEchoDeadline bounds the fast ping run on Linux (-w).
	icmpEchoDeadline = 4 * time.Second
	// icmpEchoFallbackDeadline bounds the BusyBox/compat retry when -i 0.2 is rejected.
	icmpEchoFallbackDeadline = 11 * time.Second
	// icmpEchoDarwinTimeout bounds the fast ping run on Darwin (-t).
	icmpEchoDarwinTimeout = 5 * time.Second
	// icmpEchoOverallWait is the exec-context cap covering platforms whose
	// flags only bound per-reply waits (Windows -w).
	icmpEchoOverallWait   = 14 * time.Second
	icmpEchoWindowsWaitMs = 1500
)

// pingReplyTimeRE matches the per-reply RTT marker across ping flavors:
// "time=10.7 ms" (iputils/BusyBox/BSD) and "time=338ms" / "time<1ms" /
// localized "时间=338ms" (Windows).
var pingReplyTimeRE = regexp.MustCompile(`(?i)[=<]\s*(\d+(?:\.\d+)?)\s*ms`)

// icmpEchoEvidence holds ICMP echo replies collected by the system ping
// fallback for TCP-silent targets.
type icmpEchoEvidence struct {
	rtts []time.Duration
	tool string
	err  error
}

// icmpEchoProbeFunc resolves host for family and collects ICMP echo RTTs.
type icmpEchoProbeFunc func(context.Context, string, string) icmpEchoEvidence

// icmpEchoFallback runs the ICMP probe unless the run was cancelled or no
// probe is configured (tests inject nil to keep TCP-only semantics).
func icmpEchoFallback(ctx context.Context, target PingTarget, icmpProbe icmpEchoProbeFunc) icmpEchoEvidence {
	if icmpProbe == nil || ctx.Err() != nil {
		return icmpEchoEvidence{err: ctx.Err()}
	}
	return icmpProbe(ctx, target.Endpoint, target.IPFamily)
}

// systemICMPEchoProbe shells out to the system ping binary, mirroring the
// traceroute approach: no raw sockets, so unprivileged runs still work and a
// missing ping binary degrades to the previous TCP-only verdict.
func systemICMPEchoProbe(ctx context.Context, host, family string) icmpEchoEvidence {
	return systemICMPEchoWith(ctx, host, family, exec.LookPath, runTraceCommand)
}

func systemICMPEchoWith(ctx context.Context, host, family string, lookPath traceLookPathFunc, run traceRunCommandFunc) icmpEchoEvidence {
	ip, err := resolveTraceTargetForFamily(ctx, host, family)
	if err != nil {
		return icmpEchoEvidence{tool: "resolver", err: err}
	}
	spec := icmpCommandSpecFor(ip)
	runCtx, cancel := context.WithTimeout(ctx, icmpEchoOverallWait)
	defer cancel()
	path, pathErr := lookPath(spec.name)
	if pathErr != nil {
		return icmpEchoEvidence{err: fmt.Errorf("ping command %s not available: %w", spec.name, pathErr)}
	}
	output, runErr := run(runCtx, path, spec.args...)
	rtts := parseICMPEchoTimes(output)
	// Stripped BusyBox builds may reject fractional "-i 0.2"; transparently
	// retry without "-i" when the command failed immediately with flag/usage text.
	if len(rtts) == 0 && runErr != nil && runtime.GOOS != "windows" && looksLikeRejectedIntervalFlag(output) {
		compat := icmpCompatCommandSpecFor(ip)
		output, runErr = run(runCtx, path, compat.args...)
		rtts = parseICMPEchoTimes(output)
	}
	if len(rtts) == 0 {
		if runErr != nil {
			return icmpEchoEvidence{err: fmt.Errorf("ping %s: %v: %s", spec.name, runErr, truncateTraceOutput(output))}
		}
		return icmpEchoEvidence{err: fmt.Errorf("ping %s produced no icmp echo replies: %s", spec.name, truncateTraceOutput(output))}
	}
	return icmpEchoEvidence{rtts: rtts, tool: spec.name}
}

func looksLikeRejectedIntervalFlag(output []byte) bool {
	lower := strings.ToLower(string(output))
	return strings.Contains(lower, "invalid") ||
		strings.Contains(lower, "unrecognized") ||
		strings.Contains(lower, "illegal option") ||
		strings.Contains(lower, "bad timing") ||
		strings.Contains(lower, "minimal interval") ||
		strings.Contains(lower, "usage:")
}

type icmpCommandSpec struct {
	name string
	args []string
}

// icmpCommandSpecFor builds the fast OS-specific ping invocation (-i 0.2 on
// Unix) for a resolved target IP.
func icmpCommandSpecFor(ip string) icmpCommandSpec {
	count := strconv.Itoa(icmpEchoCount)
	family := traceIPFamily(ip)
	if runtime.GOOS == "windows" {
		return icmpCommandSpec{name: "ping", args: []string{"-n", count, "-w", strconv.Itoa(icmpEchoWindowsWaitMs), ip}}
	}
	if runtime.GOOS == "darwin" {
		name := "ping"
		if family == "v6" {
			name = "ping6"
		}
		return icmpCommandSpec{name: name, args: []string{"-c", count, "-i", icmpEchoFastInterval, "-t", strconv.Itoa(int(icmpEchoDarwinTimeout.Seconds())), ip}}
	}
	args := []string{"-c", count, "-i", icmpEchoFastInterval, "-w", strconv.Itoa(int(icmpEchoDeadline.Seconds()))}
	if family == "v6" {
		args = append(args, "-6")
	}
	args = append(args, ip)
	return icmpCommandSpec{name: "ping", args: args}
}

func icmpCompatCommandSpecFor(ip string) icmpCommandSpec {
	count := strconv.Itoa(icmpEchoCount)
	family := traceIPFamily(ip)
	if runtime.GOOS == "darwin" {
		name := "ping"
		if family == "v6" {
			name = "ping6"
		}
		return icmpCommandSpec{name: name, args: []string{"-c", count, "-t", strconv.Itoa(int(icmpEchoFallbackDeadline.Seconds())), ip}}
	}
	args := []string{"-c", count, "-w", strconv.Itoa(int(icmpEchoFallbackDeadline.Seconds()))}
	if family == "v6" {
		args = append(args, "-6")
	}
	args = append(args, ip)
	return icmpCommandSpec{name: "ping", args: args}
}

// parseICMPEchoTimes extracts per-reply RTTs from ping output. Only lines
// carrying a TTL marker count as echo replies, which skips summary lines
// (rtt min/avg/max/mdev, Windows round-trip averages) across locales.
func parseICMPEchoTimes(output []byte) []time.Duration {
	rtts := make([]time.Duration, 0, icmpEchoCount)
	for line := range strings.SplitSeq(string(output), "\n") {
		if !strings.Contains(strings.ToLower(line), "ttl=") {
			continue
		}
		match := pingReplyTimeRE.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		ms, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			continue
		}
		rtts = append(rtts, time.Duration(ms*float64(time.Millisecond)))
	}
	return rtts
}
