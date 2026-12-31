package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-CTB-03, -04 and -08: contracts/lean/Abastevo/Rules/DefenseContributor.lean.
func TestLeanDefenseGitHubNames(t *testing.T) {
	leancontract.Replay(t, "defense/github-login", ValidGitHubLogin)
	leancontract.Replay(t, "defense/gist-id", ValidGistID)
}

func TestLeanDefenseProfileLinks(t *testing.T) {
	leancontract.Replay(t, "defense/profile-links", func(c []Link) *[]string {
		accepted, ok := ValidateLinks(c)
		if !ok {
			return nil
		}
		urls := []string{}
		for _, link := range PublicLinks(accepted) {
			urls = append(urls, link.URL)
		}
		return &urls
	})
}
