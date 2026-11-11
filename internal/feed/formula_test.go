package feed

import "testing"

func TestAFormulaNameMayBePastedInABrewCommandOnlyWhenItIsASafeWord(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"plain name", "wget", true},
		{"versioned name", "node@20", true},
		{"dotted version", "openssl@3.5", true},
		{"dash inside", "gcc-14", true},
		{"plus", "a+b", true},
		{"underscore", "x_y", true},
		{"leading digit", "7zip", true},
		{"empty", "", false},
		{"leading dash reads as an option", "-rf", false},
		{"cask option", "--cask", false},
		{"capital", "Wget", false},
		{"space", "a b", false},
		{"slash", "a/b", false},
		{"semicolon", "a;b", false},
		{"command substitution", "a$(x)", false},
		{"trailing newline", "a\n", false},
		{"leading dot", ".hidden", false},
		{"leading at", "@x", false},
		{"quote", "a'b", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidFormulaName(tt.in); got != tt.want {
				t.Errorf("ValidFormulaName(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
