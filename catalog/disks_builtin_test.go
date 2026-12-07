package catalog

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/sysinfo"
)

func TestResolveDiskTargetsSupportsMultiPathAndAutoMounts(t *testing.T) {
	d1 := t.TempDir()
	d2 := t.TempDir()

	multi := ResolveDiskTargets(d1+","+d2, nil)
	if len(multi) != 2 || multi[0].Label == "" || multi[1].Label == "" {
		t.Fatalf("expected 2 labeled disk targets, got %+v", multi)
	}

	defs := HardwareDefinitionsWithConfig(BuildConfig{
		DiskPath:      d1 + "," + d2,
		HardwareTools: []string{HardwareToolBuiltin},
	})
	var diskNames []string
	for _, def := range defs {
		if def.Category == "Disk" {
			diskNames = append(diskNames, def.Name)
		}
	}
	// 4 builtin disk modes * 2 mounts = 8 definitions
	if len(diskNames) != 8 {
		t.Fatalf("expected 8 multi-mount builtin disk workloads, got %d: %v", len(diskNames), diskNames)
	}
	if !strings.Contains(diskNames[0], "["+filepath.Clean(d1)+"]") {
		t.Fatalf("expected mount suffix in %q", diskNames[0])
	}

	autoTargets := ResolveDiskTargets("auto", []sysinfo.DiskInfo{
		{Device: "tmpfs", Mountpoint: "/run", FSType: "tmpfs", TotalBytes: 8 << 30},
		{Device: "/dev/vda1", Mountpoint: d1, FSType: "ext4", TotalBytes: 40 << 30},
		{Device: "/dev/vdb1", Mountpoint: d2, FSType: "xfs", TotalBytes: 100 << 30},
	})
	if len(autoTargets) != 2 {
		t.Fatalf("expected 2 physical mounts from auto, got %+v", autoTargets)
	}
}
