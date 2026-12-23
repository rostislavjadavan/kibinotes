package version

import (
	"crypto/sha256"
	"encoding/hex"
	"runtime/debug"
	"strings"
)

// Version and Commit are optionally injected at build time via -ldflags.
var (
	Version = "dev"
	Commit  = ""
)

// Display returns the human-readable application version (e.g. "v0.9.3" or "dev").
func Display() string {
	v := strings.TrimSpace(Version)
	if v == "" {
		return "dev"
	}
	return v
}

// ShortCommit returns the short git commit SHA injected via -ldflags or Go VCS build info.
func ShortCommit() string {
	c := strings.TrimSpace(Commit)
	if c == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" && s.Value != "" {
					c = s.Value
					break
				}
			}
		}
	}
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// ComputeBuildID produces a short, deterministic fingerprint from the build version,
// commit SHA, and embedded index.html bytes.
func ComputeBuildID(ver, commit string, indexHTML []byte) string {
	h := sha256.New()
	h.Write([]byte(strings.TrimSpace(ver)))
	h.Write([]byte("\n"))
	h.Write([]byte(strings.TrimSpace(commit)))
	h.Write([]byte("\n"))
	h.Write(indexHTML)
	return hex.EncodeToString(h.Sum(nil))[:16]
}
