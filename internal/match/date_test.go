package match

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
)

func TestWhatReadsAsADateOfAnotherVersionLine(t *testing.T) {
	tests := []struct {
		name, value, installed string
		want                   bool
	}{
		{"year, month and day with dots", "2025.09.17", "3.31.15", true},
		{"year, month and day with dashes", "2025-09-17", "3.31.15", true},
		{"year, month and day with slashes", "2025/09/17", "3.31.15", true},
		{"a date with a build after a non-digit", "2025.09.17-25b418f", "3.31.15", true},
		{"a date followed by a digit is not a date", "2025.09.171", "3.31.15", false},
		{"mixed separators are not a date", "2025.09-17", "3.31.15", false},
		{"month, day and year", "03/31/2026", "3.31.15", true},
		{"day, month and year", "31/03/2026", "3.31.15", true},
		{"a month above 12 both ways is not a date", "13/13/2026", "3.31.15", false},
		{"a month above 12 is not a date", "2025.13.01", "3.31.15", false},
		{"a day of 0 is not a date", "2025.09.00", "3.31.15", false},
		{"a year before 1990 is not a date", "1989.09.17", "3.31.15", false},
		{"a year after 2099 is not a date", "2100.09.17", "3.31.15", false},
		{"a one-digit month stays a version", "2024.1.1", "3.31.15", false},
		{"a date against a calendar version", "2025.09.17", "2024.3.1", false},
		{"a date against a calendar version with a prefix", "2025.09.17", "v2024.3.1", false},
		{"a first run of more than four digits is not a year", "2025.09.17", "20240101", true},
		{"a first run that is not a year in range", "2025.09.17", "1900.1", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dateOfOtherLine(feed.EcoMacApp, tt.value, tt.installed); got != tt.want {
				t.Errorf("dateOfOtherLine(%q, %q) = %v, want %v", tt.value, tt.installed, got, tt.want)
			}
		})
	}
}
