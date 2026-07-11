package app

import "testing"

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		left, right string
		want        int
	}{
		{"0.0.2", "0.0.1", 1},
		{"v1.2.0", "1.2", 0},
		{"1.10.0", "1.9.9", 1},
		{"2.0.0", "10.0.0", -1},
	}
	for _, tt := range tests {
		if got := compareVersions(tt.left, tt.right); got != tt.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tt.left, tt.right, got, tt.want)
		}
	}
}

func TestNormalizeVersionRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{"", "dev", "1.2.3.4", "1.x.0"} {
		if got := normalizeVersion(value); got != "" {
			t.Errorf("normalizeVersion(%q) = %q, want empty", value, got)
		}
	}
}
