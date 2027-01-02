package config

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestDeployEnvExampleCoversAllRuntimeKeys(t *testing.T) {
	configSrc, err := os.ReadFile("config.go")
	if err != nil {
		t.Fatal(err)
	}
	mainSrc, err := os.ReadFile(filepath.Join("..", "..", "cmd", "server", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, m := range regexp.MustCompile(`env\("([A-Z0-9_]+)"`).FindAllStringSubmatch(string(configSrc), -1) {
		want[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`envInt\("([A-Z0-9_]+)"`).FindAllStringSubmatch(string(configSrc), -1) {
		want[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`os\.Getenv\("([A-Z0-9_]+)"`).FindAllStringSubmatch(string(mainSrc), -1) {
		want[m[1]] = true
	}
	if len(want) != 43 {
		t.Fatalf("runtime env key count = %d, want 43", len(want))
	}
	examplePath := filepath.Join("..", "..", "deploy", ".env.example")
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	lineRe := regexp.MustCompile(`^([A-Z0-9_]+)=(.*)$`)
	got := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		m := lineRe.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf(".env.example malformed line: %q", line)
		}
		if _, dup := got[m[1]]; dup {
			t.Fatalf(".env.example duplicate key %s", m[1])
		}
		got[m[1]] = m[2]
	}
	var missing, extra []string
	for key := range want {
		if _, ok := got[key]; !ok {
			missing = append(missing, key)
		}
	}
	for key := range got {
		if !want[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) != 0 || len(extra) != 0 {
		t.Fatalf(".env.example coverage mismatch: missing=%v extra=%v", missing, extra)
	}
	if got["ADMIN_TOKEN"] != "" || got["BOOTSTRAP_ADMIN_PASSWORD"] != "" || got["BOOTSTRAP_ADMIN_EMAIL"] != "" {
		t.Fatal(".env.example must not ship enabled admin/bootstrap credentials")
	}
	if strings.Contains(string(raw), "BEGIN PRIVATE KEY") {
		t.Fatal(".env.example must not ship a private key")
	}
	if regexp.MustCompile(`(?i)(https?://|ssh://|git@)`).Match(raw) {
		t.Fatal(".env.example must not contain concrete repository or service URLs")
	}
	credentialURLRe := regexp.MustCompile(`://[^\s:@/]+:[^\s@/]+@([^\s:/?#]+)`)
	for _, m := range credentialURLRe.FindAllStringSubmatch(string(raw), -1) {
		if !strings.HasPrefix(m[1], "REPLACE_WITH_") {
			t.Fatalf(".env.example must not embed credentials for a concrete host %q", m[1])
		}
	}
}

func TestDeploymentDocsCrossLinks(t *testing.T) {
	read := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if len(data) == 0 {
			t.Fatalf("%s is empty", rel)
		}
		return string(data)
	}
	readme := read("README.md")
	en := read(filepath.Join("docs", "deployment.md"))
	zh := read(filepath.Join("docs", "zh-CN", "deployment.md"))
	if !strings.Contains(readme, "docs/deployment.md") || !strings.Contains(readme, "docs/zh-CN/deployment.md") {
		t.Fatal("README must link both English and Chinese deployment guides")
	}
	if !strings.Contains(en, "zh-CN/deployment.md") || !strings.Contains(en, "README.md") {
		t.Fatal("English deployment guide must link the Chinese supplement and README")
	}
	if !strings.Contains(zh, "../deployment.md") || !strings.Contains(zh, "../../README.md") {
		t.Fatal("Chinese supplement must link back to canonical English guide and README")
	}
}
