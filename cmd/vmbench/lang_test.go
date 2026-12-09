package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/i18n"
)

func withLang(t *testing.T, lang string) {
	t.Helper()
	if !i18n.SetLang(lang) {
		t.Fatalf("SetLang(%q) failed", lang)
	}
	t.Cleanup(func() { i18n.SetLang("en") })
}

func withLangEnv(t *testing.T, lang string) {
	t.Helper()
	if lang == "" {
		t.Setenv("VMBENCH_LANG", "")
		return
	}
	t.Setenv("VMBENCH_LANG", lang)
}

func captureStderr(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	original := os.Stderr
	file, err := os.CreateTemp(t.TempDir(), "stderr-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		os.Stderr = original
		_ = file.Close()
	}()
	os.Stderr = file
	code := fn()
	os.Stderr = original
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(output), code
}

func TestUsageLocalized(t *testing.T) {
	cases := []struct {
		lang string
		want []string
	}{
		{"en", []string{"vmbench — cross-platform VPS", "Usage:", "vmbench run [flags]", "self-update to the latest GitHub release", "show version"}},
		{"zh-CN", []string{"vmbench — 跨平台 VPS", "用法:", "vmbench run [flags]", "自升级到最新 GitHub 发布版本", "显示版本"}},
	}
	for _, c := range cases {
		withLang(t, c.lang)
		var buf bytes.Buffer
		printUsage(&buf)
		for _, want := range c.want {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("printUsage [%s] missing %q:\n%s", c.lang, want, buf.String())
			}
		}
	}
}

func TestRootHelpLocalized(t *testing.T) {
	cases := []struct {
		lang string
		want []string
	}{
		{"en", []string{"vmbench run [flags]", "Presets:", "Flags:", "-q, --quick", "streaming unlock", "vmbench update"}},
		{"zh-CN", []string{"vmbench run [flags]", "预设:", "参数:", "-q, --quick", "流媒体解锁", "vmbench update"}},
	}
	for _, c := range cases {
		withLang(t, c.lang)
		var buf bytes.Buffer
		printRootHelp(&buf)
		for _, want := range c.want {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("printRootHelp [%s] missing %q:\n%s", c.lang, want, buf.String())
			}
		}
	}
}

func TestRunHelpLocalized(t *testing.T) {
	for _, tc := range []struct {
		lang   string
		header string
	}{
		{"en", "Usage: vmbench run [flags]"},
		{"zh-CN", "用法: vmbench run [flags]"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			withLangEnv(t, tc.lang)
			output, code := captureStdout(t, func() int { return run([]string{"run", "--help"}) })
			if code != 0 {
				t.Fatalf("run --help exit = %d, want 0", code)
			}
			line, _, _ := strings.Cut(output, "\n")
			if line != tc.header {
				t.Errorf("run --help first line = %q, want %q", line, tc.header)
			}
		})
	}
}

func TestValidationErrorLocalized(t *testing.T) {
	cases := []struct {
		lang string
		want string
	}{
		{"", "error: --iterations must be between 1 and 9"},
		{"zh-CN", "错误: --iterations 必须在 1 到 9 之间"},
	}
	for _, c := range cases {
		withLangEnv(t, c.lang)
		output, code := captureStderr(t, func() int { return run([]string{"run", "--iterations", "0"}) })
		if code != 2 {
			t.Fatalf("--iterations 0 [%s] exit = %d", c.lang, code)
		}
		if !strings.Contains(output, c.want) {
			t.Errorf("[%s] stderr missing %q:\n%s", c.lang, c.want, output)
		}
	}
}

func TestLangFlagOverridesEnv(t *testing.T) {
	withLangEnv(t, "en")
	output, code := captureStderr(t, func() int { return run([]string{"run", "--lang", "zh-CN", "--iterations", "0"}) })
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(output, "错误: --iterations 必须在 1 到 9 之间") {
		t.Errorf("--lang zh-CN did not override VMBENCH_LANG=en:\n%s", output)
	}
}
