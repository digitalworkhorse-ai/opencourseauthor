// Package h5passets holds the H5P core and editor (GPL-3.0, H5P Group) and the
// content types. Run scripts/fetch-h5p.sh before building. The files are not in
// this repository.
package h5passets

import "embed"

//go:embed core editor
var Files embed.FS

//go:embed content-types.zip
var ContentTypes []byte
