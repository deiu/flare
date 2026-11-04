// Package render stands in for a dependency that the fixture imports, but
// whose vulnerable function the fixture never calls.
package render

// Unsafe is the function that the imported-only test record names.
func Unsafe(s string) string { return s }

// Safe is the function the fixture calls, so that the import is used.
func Safe(s string) string { return s }
