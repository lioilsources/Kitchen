package buildinfo

import "testing"

func TestDescribe(t *testing.T) {
	for _, tc := range []struct {
		version  string
		settings map[string]string
		want     string
	}{
		{"", nil, "dev"},
		{"windows-test-2", nil, "windows-test-2"},
		{"", map[string]string{"vcs.revision": "8f38d0cd0bb9cece4559bf2eae5130f3b853e16c", "vcs.time": "2027-01-01T10:15:00Z"}, "8f38d0c 2027-01-01"},
		{"windows-test-2", map[string]string{"vcs.revision": "8f38d0cd0bb9", "vcs.time": "2027-01-01T10:15:00Z", "vcs.modified": "true"}, "windows-test-2, 8f38d0c+ 2027-01-01"},
	} {
		if got := describe(tc.version, tc.settings); got != tc.want {
			t.Errorf("describe(%q, %v) = %q, want %q", tc.version, tc.settings, got, tc.want)
		}
	}
}
