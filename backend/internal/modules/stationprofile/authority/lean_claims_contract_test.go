package authority

import (
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// BR-CLAIM-004, 011 and 033: contracts/lean/Abastevo/Rules/ClaimsAuthority.lean.
// A document is a number and 0 is a blank one.
func TestLeanClaimsCorporateAuthority(t *testing.T) {
	type holder struct {
		Document   int
		Name, Role string
		Powers     []string
		Branches   []int
		Until      *int64
		Joint      bool
	}
	type in struct {
		Document int
		Name     string
		Branch   int
		Role     string
		Company  []int
		People   []holder
		Now      int64
	}
	document := func(n int) string {
		if n == 0 {
			return " \t"
		}
		return fmt.Sprintf("document-%d", n)
	}
	// The establishments share the root of the number: only the last digits tell them apart.
	branch := func(n int) string { return fmt.Sprintf("112223330001%02d", n) }
	leancontract.Replay(t, "claims/corporate-authority", func(c in) Outcome {
		query := AuthorityQuery{
			Applicant: Person{Document: document(c.Document), Name: c.Name},
			Claim:     BranchClaim{CNPJ: branch(c.Branch), Role: c.Role},
			Company:   CompanyFacts{Branches: map[string]bool{}},
			At:        time.Unix(c.Now, 0),
		}
		for _, n := range c.Company {
			query.Company.Branches[branch(n)] = true
		}
		for _, p := range c.People {
			record := PersonAuthority{Document: document(p.Document), Name: p.Name, Role: p.Role, Powers: p.Powers}
			for _, n := range p.Branches {
				record.Branches = append(record.Branches, branch(n))
			}
			if p.Until != nil {
				record.MandateUntil = time.Unix(*p.Until, 0)
			}
			if p.Joint {
				record.JointWith = document(9)
			}
			query.Company.People = append(query.Company.People, record)
		}
		return Verify(query).Outcome
	})
}
