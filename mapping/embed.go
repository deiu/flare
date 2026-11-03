// Package mappingdata holds the product mapping file built into the binary.
package mappingdata

import _ "embed"

// Products is the content of products.yaml. The pipeline uses it when the
// configuration sets no mapping_file.
//
//go:embed products.yaml
var Products []byte
