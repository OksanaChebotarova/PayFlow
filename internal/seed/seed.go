// Package seed embeds the development/test fixture that pre-provisions the
// merchants (feature ADR-0010). It is not a migration: the shipped schema
// carries no fixture rows.
package seed

import "embed"

// MerchantsFile is the name of the merchants fixture inside FS.
const MerchantsFile = "merchants.sql"

// FS holds the seed SQL files.
//
//go:embed merchants.sql
var FS embed.FS
