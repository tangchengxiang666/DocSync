package springboot

import (
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Parser implements Java Spring Boot static analysis.
type Parser struct{}

func New() *Parser { return &Parser{} }

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	resolver := NewResolver()
	if err := resolver.ScanDir(srcDir); err != nil {
		return nil, err
	}
	var all []ir.Endpoint
	for _, path := range resolver.ScannedFiles() {
		types, err := resolver.TypesForFile(path)
		if err != nil {
			continue
		}
		all = append(all, extractContract(types, resolver, path)...)
	}
	for i := range all {
		all[i].Method = strings.ToUpper(all[i].Method)
		all[i].Path = ir.NormalizeHTTPPath(all[i].Path)
	}
	return &ir.Contract{Endpoints: all}, nil
}
