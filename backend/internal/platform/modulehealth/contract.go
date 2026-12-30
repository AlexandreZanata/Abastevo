// Package modulehealth notices when one module of the product is broken
// (docs/operations/module-health.md). Every module declares a contract: the
// routes and jobs that belong to it, the facts that must hold in the database
// and what must keep happening. The API counts answers by module, the worker
// looks at all of it every five minutes and keeps the incidents.
package modulehealth

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Contract is what one module promises.
type Contract struct {
	// Module is the key of everything that is counted and stored.
	Module string
	// Label is its name in the backoffice.
	Label string
	// Paths are beginnings of route templates, whole segments only. The longest
	// one that fits a route owns it.
	Paths []string
	// Jobs are the kinds of background work of the module.
	Jobs []string
	// Checks are read-only questions to the database.
	Checks []Check
	// Probes are anonymous addresses that must answer after a release.
	Probes []Probe
}

// Check is one fact that must hold. It has Count or Last, never both.
type Check struct {
	// Name is unique in the module and never reused for another question.
	Name string
	// Rule is the business rule that the fact comes from.
	Rule string
	// Says is the sentence that a person reads when the fact does not hold.
	Says string
	// Level is how bad that is.
	Level Level
	// Every is the time between two looks.
	Every time.Duration
	// Count selects one number: the rows that break the rule.
	Count string
	// EachCompany asks Count inside every company and adds the answers. The rows
	// of a company are hidden outside of it, so without this the count is always
	// zero and looks healthy.
	EachCompany bool
	// Last selects one timestamptz: the last time that the thing happened. No
	// row or NULL means that nothing is expected now, for example because the
	// module is switched off.
	Last string
	// Limit is the greatest age of Last.
	Limit time.Duration
}

// Probe is one safe address to ask after a release.
type Probe struct {
	Path string
	// Status is the expected answer; zero is 200.
	Status int
}

var (
	moduleName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)
	// A question only reads, and only one statement at a time.
	question = regexp.MustCompile(`(?is)^\s*(select|with)\b`)
	writes   = regexp.MustCompile(`(?i)\b(insert|update|delete|merge|truncate|alter|drop|create|grant|revoke|copy|call|do|lock|nextval|setval|pg_notify|pg_sleep|for\s+update|for\s+share)\b`)
)

// Validate refuses a set of contracts that could count one thing twice or write.
func Validate(contracts []Contract) error {
	var problems []error
	say := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	modules, paths, kinds := map[string]bool{}, map[string]string{}, map[string]string{}
	for _, c := range contracts {
		if !moduleName.MatchString(c.Module) || c.Label == "" || modules[c.Module] {
			say("%q: every module needs one name and one label", c.Module)
		}
		modules[c.Module] = true
		for _, path := range c.Paths {
			if !strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
				say("%s: path %q", c.Module, path)
			}
			if other := paths[path]; other != "" {
				say("%s: path %q belongs to %s", c.Module, path, other)
			}
			paths[path] = c.Module
		}
		for _, kind := range c.Jobs {
			if other := kinds[kind]; other != "" {
				say("%s: job %q belongs to %s", c.Module, kind, other)
			}
			kinds[kind] = c.Module
		}
		names := map[string]bool{}
		for _, check := range c.Checks {
			if err := check.validate(); err != nil || names[check.Name] {
				say("%s/%s: %w", c.Module, check.Name, errors.Join(err, errRepeated(names[check.Name])))
			}
			names[check.Name] = true
		}
		for _, probe := range c.Probes {
			if !strings.HasPrefix(probe.Path, "/") || strings.ContainsAny(probe.Path, "{}* ") {
				say("%s: probe %q", c.Module, probe.Path)
			}
		}
	}
	return errors.Join(problems...)
}

func errRepeated(repeated bool) error {
	if repeated {
		return errors.New("the name is used twice")
	}
	return nil
}

func (c Check) validate() error {
	text := c.Count + c.Last
	switch {
	case !moduleName.MatchString(c.Name) || strings.HasPrefix(c.Name, "http") || strings.HasPrefix(c.Name, "jobs"):
		return errors.New("name")
	case c.Rule == "" || c.Says == "":
		return errors.New("a check needs its rule and its sentence")
	case c.Level != Degraded && c.Level != Broken:
		return errors.New("level")
	case c.Every < 5*time.Minute || c.Every > 24*time.Hour:
		return errors.New("between five minutes and one day")
	case (c.Count == "") == (c.Last == ""), (c.Last == "") != (c.Limit == 0):
		return errors.New("either Count, or Last with its Limit")
	case c.EachCompany && c.Count == "":
		return errors.New("only a Count is asked inside each company")
	case !question.MatchString(text) || writes.MatchString(text) || strings.Contains(strings.TrimRight(text, "; \n\t"), ";"):
		return errors.New("only one statement, and it only reads")
	}
	return nil
}

// Owner tells which module answers a route template. A route that no contract
// names belongs to the module of its first segment after the version, so a new
// product is watched from its first request (B-BR-MODULE-02).
func Owner(contracts []Contract, route string) string {
	best, length := "", 0
	for _, c := range contracts {
		for _, path := range c.Paths {
			if len(path) > length && (route == path || strings.HasPrefix(route, path+"/")) {
				best, length = c.Module, len(path)
			}
		}
	}
	if best != "" {
		return best
	}
	for _, segment := range strings.Split(route, "/") {
		if moduleName.MatchString(segment) && !version.MatchString(segment) && segment != "admin" {
			return segment
		}
	}
	return Unassigned
}

var version = regexp.MustCompile(`^v\d+$`)

// Unassigned owns what has no name, such as an address that does not exist.
const Unassigned = "unassigned"

// OwnerOfJob tells which module a job belongs to: its contract, or its own kind.
func OwnerOfJob(contracts []Contract, kind string) string {
	for _, c := range contracts {
		if slices.Contains(c.Jobs, kind) {
			return c.Module
		}
	}
	if moduleName.MatchString(kind) {
		return kind
	}
	return Unassigned
}
