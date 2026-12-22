package openapi

import (
	_ "embed" // for go:embed
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

//go:embed portal.yaml
var portalYAML []byte

// Document returns the contract, checked and with its references resolved. The
// caller owns the result.
func Document() (*openapi3.T, error) {
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromData(portalYAML)
	if err != nil {
		return nil, fmt.Errorf("read the OpenAPI document: %w", err)
	}
	if err := document.Validate(loader.Context); err != nil {
		return nil, fmt.Errorf("invalid OpenAPI document: %w", err)
	}
	return document, nil
}
