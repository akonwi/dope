// Package dope embeds the files that define dope's version and the Ard
// version it needs, so the dope CLI reads the same values as the library:
// version.ard (the shared dope version) and ard.toml (its `ard` constraint).
package dope

import _ "embed"

// VersionArd is the source of version.ard.
//
//go:embed version.ard
var VersionArd []byte

// Manifest is the source of the dope library's ard.toml.
//
//go:embed ard.toml
var Manifest []byte
