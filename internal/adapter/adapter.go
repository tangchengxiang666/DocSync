package adapter

import "github.com/docsync/docsync/internal/ir"

// SpecAdapter loads an OpenAPI spec into a Contract.
type SpecAdapter interface {
	Load() (*ir.Contract, error)
}