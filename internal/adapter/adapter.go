package adapter

import "github.com/tangchengxiang666/DocSync/internal/ir"

// SpecAdapter loads an OpenAPI spec into a Contract.
type SpecAdapter interface {
	Load() (*ir.Contract, error)
}