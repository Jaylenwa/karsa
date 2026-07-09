package llm

import "fmt"

func NewClientFromCatalog(catalog *ModelCatalog, modelRef string) (Client, *ModelSpec, error) {
	if catalog == nil {
		return nil, nil, fmt.Errorf("model catalog is not configured")
	}
	spec, err := catalog.ResolveModel(modelRef)
	if err != nil {
		return nil, nil, err
	}
	sidecar := catalog.Sidecar()
	if sidecar == nil {
		return nil, nil, fmt.Errorf("LLM sidecar is not configured")
	}
	return NewSidecarClient(sidecar, spec), spec, nil
}
