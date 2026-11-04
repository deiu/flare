//go:build !darwin

package macapps

import "errors"

// SystemProcs exists so that the package builds on other systems, where the
// engine never runs; Flare checks Mac apps only.
type SystemProcs struct{}

// Running always fails off macOS.
func (SystemProcs) Running() ([]Process, error) {
	return nil, errors.New("macapps: the process list is read on macOS only")
}
