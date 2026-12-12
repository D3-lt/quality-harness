package hooks

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var (
	probeSourceHeader = regexp.MustCompile(`^# qh-core-source-v1 ([0-9a-f]{40}|-) ([0-9a-f]{64}) ([1-9][0-9]*|-)$`)
	probeTargetEntry  = regexp.MustCompile(`^([0-9a-f]{64}) [ *](qh-(?:(?:linux|darwin)-(?:amd64|arm64)|windows-amd64\.exe))$`)
)

func probeUnproven(reason string) probeMap { return probeMap{"look": "UNPROVEN", "reason": reason} }

// A local build has a digest but no CI identity. Only a source header AND
// the checksum for this exact target can support a native attestation.
func probeNativeIdentity(manifest, target, digest string) probeMap {
	unknown := probeUnproven("native binary or its source manifest could not be read")
	var source []string
	sums := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(manifest, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "# qh-core-source-") {
			if source != nil {
				return unknown
			}
			source = probeSourceHeader.FindStringSubmatch(line)
			if source == nil {
				return unknown
			}
		} else if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
			row := probeTargetEntry.FindStringSubmatch(line)
			if row == nil || sums[row[2]] != "" {
				return unknown
			}
			sums[row[2]] = row[1]
		}
	}
	if digest == "" || len(sums) == 0 {
		return unknown
	}
	if sums[target] != digest {
		return probeUnproven("native binary does not match its target checksum")
	}
	if source == nil || source[1] == "-" || source[3] == "-" {
		return probeUnproven("native binary has no committed CI source identity")
	}
	return probeMap{"look": "ok", "at": source[1], "sources": source[2], "run": source[3], "asset": target, "sha256": digest}
}

func probeDigest(executable string) (string, error) {
	file, err := os.Open(executable)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// All readers are now subcommands of the same executable. Hash those bytes,
// and separately check whether this plugin lives in its own clean checkout.
func probeFingerprint(executable string) (probeMap, probeMap) {
	digest, err := probeDigest(executable)
	readers := probeMap{"sha256": nil, "git": nil, "dirty": nil}
	if err != nil {
		readers["reason"] = "a reader file could not be read (" + dcErrorCode(err) + ")"
	} else {
		readers["sha256"] = digest
	}
	target := "qh-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		target += ".exe"
	}
	manifest, _ := dcReadBounded(filepath.Join(filepath.Dir(executable), "SHA256SUMS.txt"), 1<<20)
	native := probeNativeIdentity(manifest, target, digest)
	root, err := filepath.EvalSymlinks(pluginRoot())
	if err != nil {
		return readers, native
	}
	// Never attribute an installed bundle to an unrelated enclosing checkout.
	marker := filepath.Join(root, ".claude-plugin", "bundle.json")
	if data, err := dcReadBounded(marker, 1<<20); !os.IsNotExist(err) {
		if err == nil && probeParse(data)["schema"] == "qh-plugin-bundle-v1" {
			readers["bundled"] = true
		}
		return readers, native
	}
	head := git(30*time.Second, nil, "-C", root, "rev-parse", "--show-toplevel", "HEAD")
	if head.err != nil {
		readers["gitReason"] = "git could not be run (" + head.errorCode() + ")"
	} else if head.status == 0 {
		top, commit, ok := strings.Cut(strings.TrimSpace(head.stdout), "\n")
		resolved, e := filepath.EvalSymlinks(strings.TrimSpace(top))
		if ok && e == nil && resolved == filepath.Dir(root) && commit != "" {
			readers["git"] = commit
			status := git(30*time.Second, nil, "-C", resolved, "status", "--porcelain", "--untracked-files=all", "--", filepath.Base(root), "core", "go")
			if status.err == nil && status.status == 0 {
				readers["dirty"] = strings.TrimSpace(status.stdout) != ""
			}
		}
	}
	return readers, native
}
