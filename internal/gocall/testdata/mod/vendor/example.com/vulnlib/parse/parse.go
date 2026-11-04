// Package parse stands in for a dependency with a vulnerable function.
package parse

// Unsafe is the function that the called-symbol test record names.
func Unsafe(s string) string { return s }
