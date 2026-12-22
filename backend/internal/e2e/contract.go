package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
)

// Contract compares answers with an OpenAPI document and remembers which
// operations a run used.
type Contract struct {
	document *openapi3.T
	mu       sync.Mutex
	used     map[string]bool
}

// LoadContract reads one document of contracts/openapi.
func LoadContract(path string) (*Contract, error) {
	document, err := openapi3.NewLoader().LoadFromFile(path)
	if err != nil {
		return nil, err
	}
	return &Contract{document: document, used: map[string]bool{}}, nil
}

var pathParameter = regexp.MustCompile(`\{[^/}]+\}`)

// Check fails the journey unless the operation, the status, the media type and
// the body of the answer are the documented ones.
func (c *Contract) Check(t T, method, path string, answer Answer) {
	t.Helper()
	plain, _, _ := strings.Cut(path, "?")
	for _, template := range c.document.Paths.InMatchingOrder() {
		pattern := regexp.MustCompile("^" + pathParameter.ReplaceAllString(template, "[^/]+") + "$")
		operation := c.document.Paths.Value(template).GetOperation(method)
		if operation == nil || !pattern.MatchString(plain) {
			continue
		}
		if err := documented(operation, answer); err != nil {
			t.Errorf("%s %s: %v", method, path, err)
		}
		if answer.Status == http.StatusOK {
			c.mu.Lock()
			c.used[method+" "+template] = true
			c.mu.Unlock()
		}
		return
	}
	t.Errorf("%s %s is not in the contract", method, path)
}

func documented(operation *openapi3.Operation, answer Answer) error {
	reference := operation.Responses.Status(answer.Status)
	if reference == nil {
		reference = operation.Responses.Default()
	}
	if reference == nil {
		return fmt.Errorf("status %d is not documented", answer.Status)
	}
	media, _, _ := strings.Cut(answer.Header.Get("Content-Type"), ";")
	content := reference.Value.Content.Get(media)
	if content == nil || content.Schema == nil {
		return fmt.Errorf("status %d with undocumented media type %q", answer.Status, media)
	}
	var value any
	if err := json.Unmarshal(answer.Raw, &value); err != nil {
		return fmt.Errorf("status %d is not JSON: %w", answer.Status, err)
	}
	if err := content.Schema.Value.VisitJSON(value); err != nil {
		return fmt.Errorf("status %d departs from its schema: %w", answer.Status, err)
	}
	return nil
}

// Unused lists the operations that never answered 200 in this run.
func (c *Contract) Unused() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for path, item := range c.document.Paths.Map() {
		for method := range item.Operations() {
			if !c.used[method+" "+path] {
				out = append(out, method+" "+path)
			}
		}
	}
	return out
}
