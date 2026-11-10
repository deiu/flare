package feed

import (
	"regexp"
	"strings"
)

// FilterSet names the set of filters that decide which OSV entries the feed
// leaves out (design sections 4.1 to 4.4b). The manifest carries it, so that
// an engine can tell that findings left because the feed dropped their data,
// not because a fix was installed (ruling R521). Raise it with every change
// of LeftOutSource or of a filter in internal/osvjson, together with the OSV
// converter version of internal/source/osv, else an engine counts the
// findings that a new filter removes as done.
const FilterSet = "1"

// debianKernel matches the Debian kernel source "linux" and a versioned
// kernel source such as "linux-6.12" (a backport). The pattern is exact on
// purpose: linux-ftpd, linux-atm, linuxptp and linux-pam are user-space
// packages that run in a container and stay (design 4.1, ruling R520).
var debianKernel = regexp.MustCompile(`^linux(-[0-9]+\.[0-9]+)?$`)

// debianLeftOut is the code that a container cannot run: CPU microcode,
// firmware, the boot loader shim, and kernel modules (design 4.2). qemu,
// xen, grub2, edk2 and the user-space NVIDIA drivers have parts that run in a
// container, so they are not in the list.
var debianLeftOut = map[string]bool{
	"intel-microcode":                true,
	"amd64-microcode":                true,
	"firmware-nonfree":               true,
	"shim":                           true,
	"zfs-linux":                      true,
	"nvidia-open-gpu-kernel-modules": true,
}

// alpineKernels are the Alpine kernel packages, by exact name (design 4.4b).
// linux-headers and linux-pam stay: in Alpine each is a package of its own
// (its own origin), not a kernel, so an entry of it is about that package.
var alpineKernels = map[string]bool{
	"linux-lts":   true,
	"linux-grsec": true,
	"linux-virt":  true,
	"linux-edge":  true,
}

// LeftOutSource reports whether the feed leaves out every entry of the source
// package name in ecosystem, because the code of that package never runs in
// a container or on a Mac: a container runs on the host's kernel, and a Mac
// never runs a Debian or Alpine kernel or its firmware (hide-only-on-evidence,
// design 4.1, 4.2 and 4.4b). The pipeline calls it for each OSV entry, and
// the engine calls it with the source name of an image package, so that the
// two can never disagree on which packages have no data. Ubuntu and every
// other ecosystem give false: Ubuntu is not filtered (design 5b).
func LeftOutSource(ecosystem, name string) bool {
	switch {
	case strings.HasPrefix(ecosystem, "Debian:"):
		return debianKernel.MatchString(name) || debianLeftOut[name]
	case strings.HasPrefix(ecosystem, "Alpine:"):
		return alpineKernels[name]
	}
	return false
}
