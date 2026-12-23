package version_test

import (
	"testing"

	"kibinotes/internal/version"
)

func TestComputeBuildID(t *testing.T) {
	a := version.ComputeBuildID("v0.9.2", "abc1234", []byte("<html><script src='/assets/index-111.js'></script></html>"))
	b := version.ComputeBuildID("v0.9.2", "abc1234", []byte("<html><script src='/assets/index-111.js'></script></html>"))
	if len(a) != 16 {
		t.Fatalf("expected 16-char build ID, got %q", a)
	}
	if a != b {
		t.Fatalf("expected deterministic build ID, got %q != %q", a, b)
	}

	diffAsset := version.ComputeBuildID("v0.9.2", "abc1234", []byte("<html><script src='/assets/index-222.js'></script></html>"))
	if diffAsset == a {
		t.Fatalf("expected build ID to change when index.html changes")
	}

	diffVer := version.ComputeBuildID("v0.9.3", "abc1234", []byte("<html><script src='/assets/index-111.js'></script></html>"))
	if diffVer == a {
		t.Fatalf("expected build ID to change when version changes")
	}

	diffCommit := version.ComputeBuildID("v0.9.2", "def5678", []byte("<html><script src='/assets/index-111.js'></script></html>"))
	if diffCommit == a {
		t.Fatalf("expected build ID to change when commit changes")
	}
}
