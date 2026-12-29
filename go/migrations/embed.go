// Package migrations holds the goose migrations.
//
// The first 26 files are the Prisma migrations verbatim, one file each, so that a
// database Prisma already migrated can be adopted file by file. Until the
// TypeScript service is deleted, a schema change needs both (see
// migrations_test.go); after that, add files here only.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
