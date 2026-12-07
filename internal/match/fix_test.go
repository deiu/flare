package match

import (
	"reflect"
	"testing"
)

func TestChooseFix(t *testing.T) {
	tests := []struct {
		name      string
		eco       string
		installed string
		fixed     []string
		want      Fix
	}{
		{"both fixes are in a lower major", "npm", "6.2.0", []string{"5.12.0", "4.4.6"}, Fix{NoFix: true}},
		{"same major wins over a higher one", "npm", "6.2.0", []string{"6.2.5", "7.0.1"}, Fix{Version: "6.2.5"}},
		{"lower major is skipped for a higher one", "npm", "6.2.0", []string{"5.12.0", "7.0.1"}, Fix{Version: "7.0.1", OtherMajor: true}},
		{"same major beats a lower and a higher major", "npm", "4.4.1", []string{"5.12.0", "4.4.6"}, Fix{Version: "4.4.6"}},
		{"lowest of several in the same major", "npm", "1.0.0", []string{"1.5.0", "1.2.0", "1.9.0"}, Fix{Version: "1.2.0"}},
		{"lowest of several in a higher major", "npm", "1.0.0", []string{"3.1.0", "2.4.0", "2.2.0"}, Fix{Version: "2.2.0", OtherMajor: true}},
		{"already at the fix", "npm", "1.2.0", []string{"1.2.0"}, Fix{NoFix: true}},
		{"no fixed versions", "npm", "1.2.0", nil, Fix{NoFix: true}},
		{"0.x minor is its own line", "npm", "0.4.1", []string{"0.5.0", "0.4.3"}, Fix{Version: "0.4.3"}},
		{"0.x fix in the next minor is another line", "npm", "0.4.1", []string{"0.5.0"}, Fix{Version: "0.5.0", OtherMajor: true}},
		{"Debian has no major rule", "Debian:12", "1.2-3", []string{"1.2-3+deb12u1"}, Fix{Version: "1.2-3+deb12u1"}},
		{"Debian picks the lowest above installed", "Debian:12", "1.2-3", []string{"2.0-1", "1.2-3+deb12u2", "1.2-3+deb12u1", "1.2-2"}, Fix{Version: "1.2-3+deb12u1"}},
		{"Go module v0 minor bump stays in the line", "Go", "0.14.0", []string{"0.41.0"}, Fix{Version: "0.41.0"}},
		{"Go module v0 to v1 is another major", "Go", "0.14.0", []string{"1.0.0"}, Fix{Version: "1.0.0", OtherMajor: true}},
		{"Go stdlib line is two numbers", "Go:stdlib", "go1.22.1", []string{"1.22.5", "1.23.2"}, Fix{Version: "1.22.5"}},
		{"Go stdlib next line is another major", "Go:stdlib", "1.22.1", []string{"1.21.9", "1.23.2"}, Fix{Version: "1.23.2", OtherMajor: true}},
		{"Homebrew revision is above the same version", "Homebrew", "2.9.3", []string{"2.9.3_1"}, Fix{Version: "2.9.3_1"}},
		{"fixed version that does not compare is skipped", "Flare:macapp", "2.0", []string{"2.0b", "2.5"}, Fix{Version: "2.5"}},
		{"only fixed versions that do not compare", "Flare:macapp", "2.0", []string{"2.0b", ""}, Fix{NoFix: true}},
		{"a fix with a letter suffix above installed is chosen", "Flare:macapp", "1.14.11b", []string{"1.19.9b"}, Fix{Version: "1.19.9b"}},
		{"installed that does not compare", "Flare:macapp", "1.0 (beta)", []string{"2.0"}, Fix{NoFix: true}},
		{"installed major unknown, fix above it is kept", "Go:stdlib", "1", []string{"1.22.5"}, Fix{Version: "1.22.5"}},
		{"the fix of an ESR range has no prefix", "Flare:macapp", "68.5", []string{"74", "ESR68.6"}, Fix{Version: "68.6"}},
		{"a date is not a fix of a version that does not start with a year", "Flare:macapp", "3.31.15", []string{"2025.09.17", "3.40.0"}, Fix{Version: "3.40.0"}},
		{"only a date is no fix of a version that does not start with a year", "Flare:macapp", "3.31.15", []string{"2025.09.17-25b418f", "2025.09.17"}, Fix{NoFix: true}},
		{"a date is a fix of a calendar version", "Flare:macapp", "2024.3.1", []string{"2024.11.05"}, Fix{Version: "2024.11.05"}},
		{"installed major unknown, nothing above it", "Go:stdlib", "1", []string{"0.9"}, Fix{NoFix: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ChooseFix(tt.eco, tt.installed, tt.fixed); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ChooseFix = %+v, want %+v", got, tt.want)
			}
		})
	}
}
