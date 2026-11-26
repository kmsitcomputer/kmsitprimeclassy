package transactionimport

import (
	_ "embed"
	"errors"
)

var ErrTemplateNotFound = errors.New("import template not found")

//go:embed approved_template.xlsx
var approvedTemplate []byte

//go:embed approved_example_template.xlsx
var approvedExampleTemplate []byte

func TemplateWorkbook(kind string) ([]byte, string, error) {
	switch kind {
	case "blank":
		return append([]byte(nil), approvedTemplate...), "PrimeClassy-Import-Template.xlsx", nil
	case "example":
		return append([]byte(nil), approvedExampleTemplate...), "PrimeClassy-Import-Template-Example.xlsx", nil
	default:
		return nil, "", ErrTemplateNotFound
	}
}
