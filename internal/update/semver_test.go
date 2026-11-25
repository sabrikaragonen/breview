package update

import "testing"

func TestCompareOrdering(t *testing.T) {
	// each version is strictly older than the next
	ordered := []string{"0.1.0", "0.2.0-rc.1", "0.2.0-rc.2", "0.2.0-rc.10", "0.2.0", "0.2.1", "0.2.10", "0.3.0", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-beta", "1.0.0", "v1.0.1", "10.0.0"}
	for i := range ordered {
		for j := range ordered {
			want := 0
			switch {
			case i < j:
				want = -1
			case i > j:
				want = 1
			}
			got, ok := CompareStrings(ordered[i], ordered[j])
			if !ok || got != want {
				t.Errorf("Compare(%s, %s) = %d, %v; want %d", ordered[i], ordered[j], got, ok, want)
			}
		}
	}
	if c, _ := CompareStrings("v0.3.0", "0.3.0+build5"); c != 0 {
		t.Errorf("v prefix and build metadata must be ignored, got %d", c)
	}
}

func TestIsRelease(t *testing.T) {
	for v, want := range map[string]bool{
		"0.2.0": true, "v0.2.0": true, "1.2.3-rc.1": true,
		"dev": false, "": false, "0.2": false, "latest": false, "01.2.3": false,
		"v0.2.0-3-gabc1234":       false, // git describe, ahead of a tag
		"v0.2.0-3-gabc1234-dirty": false,
		"0.2.0-dirty":             false,
		"abc1234":                 false,
	} {
		if got := IsRelease(v); got != want {
			t.Errorf("IsRelease(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestArchiveName(t *testing.T) {
	if got := ArchiveName("v0.3.0", "darwin", "arm64"); got != "breview_0.3.0_darwin_arm64.tar.gz" {
		t.Error(got)
	}
	if got := ArchiveName("0.3.0", "windows", "amd64"); got != "breview_0.3.0_windows_amd64.zip" {
		t.Error(got)
	}
}
