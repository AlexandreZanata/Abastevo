package anpsource

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed layout-registry-v1.json
var registryJSON []byte

var loadRegistry = sync.OnceValues(func() ([]Column, []rune) {
	var layout struct {
		Separators []string `json:"separators"`
		Columns    []Column `json:"columns"`
	}
	if err := json.Unmarshal(registryJSON, &layout); err != nil {
		panic("anpsource: " + err.Error())
	}
	var separators []rune
	for _, separator := range layout.Separators {
		separators = append(separators, []rune(separator)...)
	}
	return layout.Columns, separators
})

// RegistryColumns lists the columns of the station registry, each with its known
// names. Every one is needed. Callers must not change it.
func RegistryColumns() []Column { columns, _ := loadRegistry(); return columns }

// RegistrySeparators lists what may be between two cells of the registry.
func RegistrySeparators() []rune { _, separators := loadRegistry(); return separators }
