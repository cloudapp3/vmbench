package catalog

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/bench"
)

func TestSysbenchCPUWorkloadPassesExplicitThreeSecondCap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "sysbench")
	script := "#!/bin/sh\necho \"    events per second:  2540.12\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	defs := HardwareDefinitionsWithConfig(BuildConfig{
		HardwareTools: []string{HardwareToolSysbench},
	})
	var single bench.Workload
	for _, d := range defs {
		if d.Name == "CPU Single-Core (sysbench)" {
			single = d.Factory("")
			break
		}
	}
	if single == nil {
		t.Fatal("CPU Single-Core (sysbench) definition not found")
	}
	if _, _, err := single.Run(context.Background()); err != nil {
		t.Fatalf("single.Run error: %v", err)
	}
	dr, ok := single.(bench.DetailReporter)
	if !ok || !strings.Contains(dr.Detail(), "--time=3") {
		t.Fatalf("sysbench CPU command = %q, want explicit --time=3 cap", dr.Detail())
	}
}

func TestFioSharedScratchReusesSingleFileAndCleansUpAfterRunAll(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	toolDir := t.TempDir()
	scratchDir := t.TempDir()
	fioBin := filepath.Join(toolDir, "fio")
	// Touch the --filename= path just like real fio does when --unlink=0.
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --filename=*)
      f="${arg#--filename=}"
      printf 'x' > "$f"
      ;;
  esac
done
printf '%s' '{"jobs":[{"read":{"iops":5000,"bw_bytes":20480000,"lat_ns":{"mean":120000},"clat_ns":{"mean":118000}},"write":{"iops":4500,"bw_bytes":18432000,"lat_ns":{"mean":130000},"clat_ns":{"mean":128000}}}]}'
`
	if err := os.WriteFile(fioBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", toolDir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	defs := HardwareDefinitionsWithConfig(BuildConfig{
		DiskPath:      scratchDir,
		HardwareTools: []string{HardwareToolFio},
	})
	if len(defs) < 2 {
		t.Fatalf("expected multiple fio definitions, got %d", len(defs))
	}
	workloads := make([]bench.Workload, 0, 2)
	workloads = append(workloads, defs[0].Factory(scratchDir), defs[1].Factory(scratchDir))

	results, _ := bench.RunAll(context.Background(), workloads, bench.RunConfig{Iterations: 1})
	if len(results) != 2 || results[0].Result.Error != "" || results[1].Result.Error != "" {
		t.Fatalf("unexpected fio results: %+v", results)
	}
	if !strings.Contains(results[0].Result.Detail, "--unlink=0") {
		t.Fatalf("expected shared fio pass to use --unlink=0, got %q", results[0].Result.Detail)
	}
	// Verify both passes shared the exact same --filename=... argument.
	extractFile := func(cmd string) string {
		for _, tok := range strings.Fields(cmd) {
			if strings.HasPrefix(tok, "--filename=") {
				return strings.TrimPrefix(tok, "--filename=")
			}
		}
		return ""
	}
	f0 := extractFile(results[0].Result.Detail)
	f1 := extractFile(results[1].Result.Detail)
	if f0 == "" || f0 != f1 {
		t.Fatalf("expected shared scratch filename across fio passes, got %q vs %q", f0, f1)
	}
	// Verify RunAll deterministically removed the shared scratch file upon completion.
	if _, err := os.Stat(f0); !os.IsNotExist(err) {
		t.Fatalf("shared fio scratch file %q should be deleted after RunAll, stat err=%v", f0, err)
	}
}
