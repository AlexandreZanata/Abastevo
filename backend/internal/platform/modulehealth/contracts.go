package modulehealth

import "slices"

// Contracts are the modules of the product, in the order of the page. A new
// module adds one entry to the file of its area (docs/operations/module-health.md).
func Contracts() []Contract {
	return slices.Concat(community(), prices(), accounts(), companies(), revenue(), administration())
}
