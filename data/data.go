// Package data embeds the case's seed data, so every run and every test can
// start from a fresh copy of the same files.
package data

import "embed"

// FS holds the seed files: users, restaurants, carts, orders, the eval rows
// and the knowledge base.
//
//go:embed *.json *.jsonl knowledge/kb.jsonl
var FS embed.FS
