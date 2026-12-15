package springboot

import (
	"os"
	"path/filepath"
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
	err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".java") {
			return err
		}
		types, err := resolver.TypesForFile(path)
		if err != nil {
			return nil
		}
		all = append(all, extractContract(types, resolver, path)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range all {
		all[i].Method = strings.ToUpper(all[i].Method)
		all[i].Path = ir.NormalizeHTTPPath(all[i].Path)
	}
	return &ir.Contract{Endpoints: all}, nil
}