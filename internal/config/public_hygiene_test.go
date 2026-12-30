package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// blockedFingerprintDigests stores lowercase SHA-256 hex digests of
// deployment and personal tokens that must not appear in tracked public
// content. Only digests live here so no plaintext token is embedded.
var blockedFingerprintDigests = map[string]bool{
	"ac0db4f88ca5ea2c9ab086224aef53dffaf8a78b5b6b080fc0d86ac8f485038c": true,
	"d325260b47989d3667624c91dcd74320c65025fcca3baf9d1c4b39beb5c94f2b": true,
	"79698494dac40b7e67d12a8468526c4511c1a80751961b5aa756aa57b056fc2b": true,
	"abd0520b21372aed8bc123e6aacf879dc6d3fd0f5f53f82dbbc28d78e22e9585": true,
	"00444a0af013aab6e52e22598646969ac40a3926e1a3b38614c9723e6f86747a": true,
	"b56fdb96f2ca8a6de1f2f42ebe30ec51625b2a96785187387ba87bef5ced3669": true,
	"d9440e97ae58a143baf5b4fee0a1cfc388ec3c7097b43f8f658a88d2f02126b7": true,
	"858421c62ea9fc1f8877924b5bda52323b544a386d03b56eb19d723ecebda411": true,
	"e0e3a2b6471d044a53a7757994b51dd33c6b3ec90e1aca21cebc8e2ae79d6d9b": true,
	"3ed58504bfc045320e24aaca78ed83508f961fdd7a2dd561ce85799fb357a2db": true,
}

// allowedDigestPaths maps an approved functional digest to the single tracked
// path where it is permitted. It is keyed by digest only; no plaintext token
// is stored. Content elsewhere in the allowed file is still scanned.
var allowedDigestPaths = map[string]string{
	"d325260b47989d3667624c91dcd74320c65025fcca3baf9d1c4b39beb5c94f2b": ".gitea/workflows/build.yml",
	"b56fdb96f2ca8a6de1f2f42ebe30ec51625b2a96785187387ba87bef5ced3669": ".gitea/workflows/build.yml",
}

var (
	publicHygieneTokenRe  = regexp.MustCompile(`[a-z0-9._:/@-]+`)
	publicHygieneEmailRe  = regexp.MustCompile(`[a-z0-9._%+\-]+@([a-z0-9.\-]+\.[a-z]{2,})`)
	publicHygieneKeyRe    = regexp.MustCompile(`-----begin [a-z0-9 ]*private key-----`)
	publicHygieneWinHome  = regexp.MustCompile(`[a-z]:\\users\\`)
	publicHygieneUnixHome = regexp.MustCompile(`/(?:home|users)/[^/\s]+/`)
)

func TestPublicRepositoryHygiene(t *testing.T) {
	root := publicHygieneRepoRoot(t)
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("list tracked files: %v", err)
	}
	var violations []string
	for _, raw := range bytes.Split(out, []byte{0}) {
		rel := string(raw)
		if rel == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			violations = append(violations, fmt.Sprintf("%s: cannot read tracked file", rel))
			continue
		}
		content := strings.ReplaceAll(string(data), "\r\n", "\n")
		for i, line := range strings.Split(content, "\n") {
			violations = append(violations, scanPublicHygieneLine(rel, i+1, line)...)
		}
	}
	if len(violations) != 0 {
		sort.Strings(violations)
		t.Fatalf("public-content hygiene violations:\n%s", strings.Join(violations, "\n"))
	}
}

func publicHygieneRepoRoot(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	root := strings.TrimRight(string(out), "\r\n")
	if root == "" {
		t.Fatal("resolve repository root: empty path")
	}
	return root
}

func scanPublicHygieneLine(rel string, lineNo int, line string) []string {
	lower := strings.ToLower(line)
	seen := map[string]bool{}
	var violations []string
	add := func(reason string) {
		if seen[reason] {
			return
		}
		seen[reason] = true
		violations = append(violations, fmt.Sprintf("%s:%d: %s", rel, lineNo, reason))
	}

	for _, match := range publicHygieneTokenRe.FindAllString(lower, -1) {
		if hygieneLineHasBlockedToken(rel, match) {
			add("prohibited deployment or personal token")
			break
		}
	}
	for _, match := range publicHygieneEmailRe.FindAllStringSubmatch(lower, -1) {
		if !allowedHygieneEmailDomain(match[1]) {
			add("email address with non-approved domain")
			break
		}
	}
	if publicHygieneKeyRe.MatchString(lower) {
		add("private key header")
	}
	if publicHygieneWinHome.MatchString(lower) || publicHygieneUnixHome.MatchString(lower) {
		add("user-home absolute path")
	}
	return violations
}

func hygieneLineHasBlockedToken(rel, match string) bool {
	candidate := trimHygieneToken(match)
	if candidate != "" && hygieneDigestBlocked(rel, candidate) {
		return true
	}
	for _, segment := range strings.Split(match, "/") {
		segment = trimHygieneToken(segment)
		if segment != "" && hygieneDigestBlocked(rel, segment) {
			return true
		}
	}
	return false
}

func trimHygieneToken(token string) string {
	return strings.Trim(token, "._:/@-_")
}

func hygieneDigestBlocked(rel, candidate string) bool {
	sum := sha256.Sum256([]byte(candidate))
	digest := hex.EncodeToString(sum[:])
	if !blockedFingerprintDigests[digest] {
		return false
	}
	if allowedPath, ok := allowedDigestPaths[digest]; ok && rel == allowedPath {
		return false
	}
	return true
}

func allowedHygieneEmailDomain(domain string) bool {
	domain = strings.TrimSuffix(domain, ".")
	switch domain {
	case "example.com", "example.net", "example.org", "example.invalid", "localhost", "users.noreply.github.com", "github.com":
		return true
	}
	return strings.HasSuffix(domain, ".example") || strings.HasSuffix(domain, ".test")
}
