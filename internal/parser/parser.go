package parser

import "github.com/docsync/docsync/internal/ir"

// CodeParser parses source code into a Contract.
type CodeParser interface {
	Parse(srcDir string) (*ir.Contract, error)
}

// IncrementalParser supports git-diff scoped parsing.
type IncrementalParser interface {
	CodeParser
	ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error)
}