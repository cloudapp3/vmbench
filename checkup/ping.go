package checkup

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/nodecatalog"
)

// provinceMatrixProber is swappable in tests so unit tests never send external packets.
var provinceMatrixProber = netio.ProbeProvinceMatrix

func runPingSection(ctx context.Context, opts Options, report *CheckupReport) {
	section := &report.Ping
	section.Status = "running"
	section.StartedTime = time.Now().Unix()
	section.IPVersion = opts.IPVersion
	scope, _ := NormalizePingScope(opts.PingScope)
	if scope == "" {
		scope = PingScopeCore
	}
	section.PingScope = scope

	runCore := scope == PingScopeCore || scope == PingScopeAll
	runProvinces := scope == PingScopeProvinces || scope == PingScopeAll

	var (
		coreManifest nodecatalog.Manifest
		coreHasCat   bool
	)
	if runCore {
		coreManifest, coreHasCat = catalogManifestForOptions(opts)
		if !coreHasCat {
			section.FinishTime = time.Now().Unix()
			section.Status = "error"
			section.Message = "resolved node catalog is required"
			return
		}
	}

	var (
		coreResults []netio.PingProbeResult
		coreOK      int
		coreTotal   int
		coreAvgSum  float64
		coreErr     error

		provMatrix *netio.ProvincePingMatrix
		provOK     int
		provTotal  int
		provErr    error

		wg sync.WaitGroup
	)

	// Run core 4-city hubs and 31-province matrix concurrently when both are
	// enabled so core gateways never serialize in front of provincial probes.
	if runCore {
		wg.Add(1)
		go func() {
			defer wg.Done()
			targets := pingTargetsForManifest(coreManifest, opts.RoutePresets, opts.IPVersion)
			results, err := netio.ProbePingTargets(ctx, targets)
			coreResults = results
			coreErr = err
			coreTotal = len(results)
			for _, item := range results {
				if item.Status == "ok" {
					coreOK++
					coreAvgSum += item.AvgLatencyMs
				}
			}
		}()
	}

	if runProvinces {
		wg.Add(1)
		go func() {
			defer wg.Done()
			emitItem(opts.OnEvent, SectionPing, "provinces-31x3", "running", "31 provinces x CT/CU/CM (1360B)")
			matrix, err := provinceMatrixProber(ctx, opts.IPVersion)
			if err != nil {
				provErr = err
				emitItem(opts.OnEvent, SectionPing, "provinces-31x3", "error", err.Error())
			} else if matrix != nil {
				provMatrix = matrix
				provOK = matrix.OKCells
				provTotal = matrix.TotalCells
				st := statusFromCounts(provOK, provTotal-provOK)
				emitItem(opts.OnEvent, SectionPing, "provinces-31x3", st, fmt.Sprintf("%d/%d cells ok", provOK, provTotal))
			}
		}()
	}

	wg.Wait()

	if runCore {
		section.Results = coreResults
	}
	if provMatrix != nil {
		section.ProvinceMatrix = provMatrix
	}
	section.FinishTime = time.Now().Unix()

	totalOK := coreOK + provOK
	totalProbed := coreTotal + provTotal

	if totalProbed == 0 {
		section.Status = "error"
		if provErr != nil {
			section.Message = provErr.Error()
		} else if coreErr != nil {
			section.Message = coreErr.Error()
		} else {
			section.Message = "no ping targets selected"
		}
		return
	}
	if totalOK == 0 {
		section.Status = "error"
		if coreErr != nil && !runProvinces {
			section.Message = coreErr.Error()
			return
		}
		if provErr != nil && !runCore {
			section.Message = provErr.Error()
			return
		}
		if coreErr != nil {
			section.Message = coreErr.Error()
			return
		}
		section.Message = fmt.Sprintf("0/%d pings ok", totalProbed)
		return
	}

	section.Status = statusFromCounts(totalOK, totalProbed-totalOK)
	var parts []string
	if runCore && coreTotal > 0 {
		if coreOK > 0 {
			parts = append(parts, fmt.Sprintf("%d/%d pings ok · avg %.1f ms", coreOK, coreTotal, coreAvgSum/float64(coreOK)))
		} else {
			parts = append(parts, fmt.Sprintf("0/%d core pings ok", coreTotal))
		}
	}
	if runProvinces && provTotal > 0 {
		parts = append(parts, fmt.Sprintf("31-prov %d/%d ok", provOK, provTotal))
	}
	section.Message = strings.Join(parts, " · ")
}

func pingTargetsForPresets(presets []string, ipVersion string) []netio.PingTarget {
	manifest, err := nodecatalog.Embedded()
	if err != nil {
		return nil
	}
	return pingTargetsForManifest(manifest, presets, ipVersion)
}

func pingTargetsForManifest(manifest nodecatalog.Manifest, presets []string, ipVersion string) []netio.PingTarget {
	targets := netio.PingTargetsFromManifest(manifest, ipVersion)
	if len(presets) == 0 {
		return targets
	}
	cities := make(map[string]struct{}, len(presets))
	carriers := make(map[string]struct{}, len(presets))
	for _, preset := range presets {
		switch strings.ToLower(strings.TrimSpace(preset)) {
		case "gz":
			cities["guangzhou"] = struct{}{}
		case "bj":
			cities["beijing"] = struct{}{}
		case "sh":
			cities["shanghai"] = struct{}{}
		case "cd":
			cities["chengdu"] = struct{}{}
		case "cernet":
			carriers["cernet"] = struct{}{}
		case "cstnet":
			carriers["cstnet"] = struct{}{}
		}
	}
	out := make([]netio.PingTarget, 0, len(targets))
	for _, target := range targets {
		_, cityMatch := cities[strings.ToLower(strings.TrimSpace(target.City))]
		_, carrierMatch := carriers[strings.ToLower(strings.TrimSpace(target.Carrier))]
		if cityMatch || carrierMatch {
			out = append(out, target)
		}
	}
	return out
}
