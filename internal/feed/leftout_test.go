package feed

import "testing"

// TestLeftOutSourceNamesOnlyTheSourcesThatNeverApply covers design sections
// 4.1, 4.2 and 4.4b: the exact kernel and firmware sources leave the feed,
// and every near name, the sources that run in a container and every other
// ecosystem stay.
func TestLeftOutSourceNamesOnlyTheSourcesThatNeverApply(t *testing.T) {
	cases := []struct {
		ecosystem, name string
		want            bool
	}{
		{"Debian:12", "linux", true},
		{"Debian:12", "linux-6.12", true},
		{"Debian:5.0", "linux-2.6", true},
		{"Debian:12", "intel-microcode", true},
		{"Debian:12", "amd64-microcode", true},
		{"Debian:12", "firmware-nonfree", true},
		{"Debian:12", "shim", true},
		{"Debian:12", "zfs-linux", true},
		{"Debian:12", "nvidia-open-gpu-kernel-modules", true},
		{"Debian:12", "linux-ftpd", false},
		{"Debian:12", "linux-atm", false},
		{"Debian:12", "linuxptp", false},
		{"Debian:12", "linux-pam", false},
		{"Debian:12", "linux-6", false},
		{"Debian:12", "linux-6.12.1", false},
		{"Debian:12", "linux-tools", false},
		{"Debian:5.0", "linux-2.6.24", false},
		{"Debian:12", "linux-signed-amd64", false},
		{"Debian:12", "qemu", false},
		{"Debian:12", "nvidia-graphics-drivers", false},
		{"Alpine:v3.20", "linux-lts", true},
		{"Alpine:v3.20", "linux-grsec", true},
		{"Alpine:v3.20", "linux-virt", true},
		{"Alpine:v3.20", "linux-edge", true},
		{"Alpine:v3.20", "linux-pam", false},
		{"Alpine:v3.20", "linux-headers", false},
		{"Alpine:v3.20", "linux", false},
		{"Alpine:v3.20", "shim", false},
		{"Ubuntu:24.04", "linux", false},
		{"npm", "linux", false},
	}
	for _, c := range cases {
		t.Run(c.ecosystem+"/"+c.name, func(t *testing.T) {
			if got := LeftOutSource(c.ecosystem, c.name); got != c.want {
				t.Errorf("LeftOutSource(%q, %q) = %v, want %v", c.ecosystem, c.name, got, c.want)
			}
		})
	}
}
