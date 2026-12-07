package catalog

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/cloudapp3/vmbench/sysinfo"
)

// DiskTarget represents one resolved directory to benchmark along with an
// optional mount label shown when 2+ disks are tested in a single run.
type DiskTarget struct {
	Dir   string
	Label string
}

var skippedMountFS = map[string]struct{}{
	"tmpfs": {}, "devtmpfs": {}, "proc": {}, "sysfs": {}, "cgroup": {}, "cgroup2": {},
	"squashfs": {}, "iso9660": {}, "ramfs": {}, "autofs": {}, "debugfs": {},
	"tracefs": {}, "securityfs": {}, "pstore": {}, "efivarfs": {}, "fusectl": {},
	"mqueue": {}, "hugetlbfs": {}, "nsfs": {}, "configfs": {}, "bpf": {},
}

// ResolveDiskTargets turns a --disk-path specification ("", "/path",
// "/p1,/p2", or "auto") into ordered DiskTarget items.
func ResolveDiskTargets(spec string, disks []sysinfo.DiskInfo) []DiskTarget {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return []DiskTarget{{Dir: os.TempDir()}}
	}

	if strings.EqualFold(trimmed, "auto") {
		targets := autoMountTargets(disks)
		if len(targets) == 0 {
			return []DiskTarget{{Dir: os.TempDir()}}
		}
		if len(targets) == 1 {
			targets[0].Label = ""
		}
		return targets
	}

	parts := strings.Split(trimmed, ",")
	out := make([]DiskTarget, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, DiskTarget{Dir: clean, Label: clean})
	}
	if len(out) == 0 {
		return []DiskTarget{{Dir: os.TempDir()}}
	}
	if len(out) == 1 {
		out[0].Label = ""
	}
	return out
}

func autoMountTargets(disks []sysinfo.DiskInfo) []DiskTarget {
	const minDiskTotalBytes = 1 << 30 // 1 GiB floor
	seenDev := make(map[string]struct{}, len(disks))
	seenMount := make(map[string]struct{}, len(disks))
	var out []DiskTarget

	for _, d := range disks {
		mp := strings.TrimSpace(d.Mountpoint)
		fs := strings.ToLower(strings.TrimSpace(d.FSType))
		if mp == "" {
			continue
		}
		if _, skip := skippedMountFS[fs]; skip {
			continue
		}
		if strings.HasPrefix(mp, "/snap/") || strings.HasPrefix(mp, "/boot") || strings.HasPrefix(mp, "/run/") || strings.HasPrefix(mp, "/proc") || strings.HasPrefix(mp, "/sys") || strings.HasPrefix(mp, "/dev") {
			continue
		}
		if d.TotalBytes > 0 && d.TotalBytes < minDiskTotalBytes {
			continue
		}
		dev := strings.TrimSpace(d.Device)
		if dev != "" {
			if _, dup := seenDev[dev]; dup {
				continue
			}
		}
		cleanMP := filepath.Clean(mp)
		if _, dup := seenMount[cleanMP]; dup {
			continue
		}
		probeDir := writableSubdirForMount(cleanMP)
		if probeDir == "" {
			continue
		}
		if dev != "" {
			seenDev[dev] = struct{}{}
		}
		seenMount[cleanMP] = struct{}{}
		out = append(out, DiskTarget{Dir: probeDir, Label: cleanMP})
	}
	return out
}

func writableSubdirForMount(mountpoint string) string {
	candidates := []string{mountpoint}
	if mountpoint == "/" {
		candidates = []string{"/var/tmp", os.TempDir(), "/"}
	} else {
		candidates = []string{filepath.Join(mountpoint, "tmp"), mountpoint}
	}
	for _, dir := range candidates {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		f, err := os.CreateTemp(dir, ".vmbench-probe-*")
		if err == nil {
			name := f.Name()
			_ = f.Close()
			_ = os.Remove(name)
			return dir
		}
	}
	return ""
}

type labeledWorkload struct {
	innerLabel string
	base       interface {
		Name() string
	}
}
