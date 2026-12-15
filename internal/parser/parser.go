package parser

import "github.com/docsync/docsync/internal/ir"

// CodeParser parses source code into a Contract.
type CodeParser interface {
	Parse(srcDir string) (*ir.Contract, error)
}