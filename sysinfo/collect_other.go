//go:build !linux && !darwin && !windows

package sysinfo

import (
	"context"
	"runtime"
	"strings"

	gcpu "github.com/shirou/gopsutil/v4/cpu"
	gmem "github.com/shirou/gopsutil/v4/mem"
)

func collectCPUInfo(ctx context.Context) (CPUInfo, []string) {
	warnings := make([]string, 0, 2)
	logical, _ := gcpu.CountsWithContext(ctx, true)
	physical, _ := gcpu.CountsWithContext(ctx, false)
	if logical <= 0 {
		logical = runtime.NumCPU()
	}
	if physical <= 0 {
		physical = logical
	}
	var brand string
	if text, err := runCommand(ctx, "sysctl", "-n", "hw.model"); err == nil {
		brand = strings.TrimSpace(text)
	}
	if brand == "" {
		if infos, err := gcpu.InfoWithContext(ctx); err == nil && len(infos) > 0 {
			brand = strings.TrimSpace(infos[0].ModelName)
		} else if err != nil {
			warnings = append(warnings, "cpu: "+err.Error())
		}
	}
	features := cpuidFeatureList()
	return CPUInfo{
		Model:         brand,
		Arch:          runtime.GOARCH,
		PhysicalCores: physical,
		LogicalCores:  logical,
		CacheSizes:    defaultCacheSizes(),
		Features:      features,
		MicroArch:     detectMicroArch(brand, runtime.GOARCH, features),
		NumaNodes:     1,
	}, warnings
}

func collectMemoryInfo(ctx context.Context) (MemoryInfo, []string) {
	vm, err := gmem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return MemoryInfo{}, []string{"memory: " + err.Error()}
	}
	return MemoryInfo{
		TotalBytes:     vm.Total,
		UsedBytes:      vm.Used,
		AvailableBytes: vm.Available,
		UsedPercent:    vm.UsedPercent,
	}, nil
}

func collectOSInfo(ctx context.Context) (OSInfo, []string) {
	sysName, _ := runCommand(ctx, "uname", "-s")
	rel, _ := runCommand(ctx, "uname", "-r")
	name := strings.TrimSpace(strings.TrimSpace(sysName) + " " + strings.TrimSpace(rel))
	if name == "" {
		name = runtime.GOOS
	}
	return buildOSInfo(name, strings.TrimSpace(rel))
}

func collectGPUInfo(_ context.Context) (*GPUInfo, []string) {
	return nil, nil
}

func collectVirtualizationFallback(ctx context.Context) VirtualizationInfo {
	if guest, err := runCommand(ctx, "sysctl", "-n", "kern.vm_guest"); err == nil {
		g := strings.ToLower(strings.TrimSpace(guest))
		if g != "" && g != "none" && g != "generic" {
			return VirtualizationInfo{System: g, Role: "guest"}
		}
	}
	return VirtualizationInfo{}
}
