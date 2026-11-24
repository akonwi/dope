// Package still embeds the files that define still's version and the Ard
// version it needs, so the still CLI reads the same values as the library:
// version.ard (the shared still version) and ard.toml (its `ard` constraint).
package still

import _ "embed"

// VersionArd is the source of version.ard.
//
//go:embed version.ard
var VersionArd []byte

// Manifest is the source of the still library's ard.toml.
//
//go:embed ard.toml
var Manifest []byte
