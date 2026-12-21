package domain

import (
	"math"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	StatsSourceGitHubStats        = "stats"
	StatsSourceGitHubContributors = "contributors"
	StatsAvatarHost               = "avatars.githubusercontent.com"
)

// GitHubContributorStat holds public repository commit statistics for one
// GitHub login as reported by GitHub's contributors graph endpoints.
type GitHubContributorStat struct {
	Login       string  `json:"login"`
	DisplayName string  `json:"display_name"`
	AvatarURL   string  `json:"avatar_url,omitempty"`
	GitHubURL   string  `json:"github_url"`
	Type        string  `json:"type,omitempty"`
	Commits     int     `json:"commits"`
	Additions   int     `json:"additions,omitempty"`
	Deletions   int     `json:"deletions,omitempty"`
	Percentage  float64 `json:"percentage"`
}

// ComputeContributorStats normalizes logins, drops invalid rows, validates
// avatar URLs strictly against avatars.githubusercontent.com, derives safe
// GitHub profile URLs, merges duplicates, sorts by commits descending and
// assigns each contributor's share rounded to one decimal place.
func ComputeContributorStats(raw []GitHubContributorStat) ([]GitHubContributorStat, int) {
	byLogin := map[string]GitHubContributorStat{}
	for _, row := range raw {
		if row.Commits <= 0 {
			continue
		}
		display := strings.TrimSpace(row.DisplayName)
		if display == "" {
			display = strings.TrimSpace(row.Login)
		}
		login := NormalizeGitHubLogin(display)
		if !ValidGitHubLogin(login) {
			login = NormalizeGitHubLogin(row.Login)
			display = login
		}
		if !ValidGitHubLogin(login) {
			continue
		}
		if !ValidGitHubLogin(display) {
			display = login
		}
		avatar := sanitizeAvatarURL(row.AvatarURL)
		typ := sanitizeContributorType(row.Type)
		existing, ok := byLogin[login]
		if ok {
			existing.Commits += row.Commits
			if row.Additions > 0 {
				existing.Additions += row.Additions
			}
			if row.Deletions > 0 {
				existing.Deletions += row.Deletions
			}
			if existing.AvatarURL == "" && avatar != "" {
				existing.AvatarURL = avatar
			}
			if existing.Type == "" && typ != "" {
				existing.Type = typ
			}
			byLogin[login] = existing
			continue
		}
		add := row.Additions
		if add < 0 {
			add = 0
		}
		del := row.Deletions
		if del < 0 {
			del = 0
		}
		byLogin[login] = GitHubContributorStat{
			Login:       login,
			DisplayName: display,
			AvatarURL:   avatar,
			GitHubURL:   "https://github.com/" + display,
			Type:        typ,
			Commits:     row.Commits,
			Additions:   add,
			Deletions:   del,
		}
	}
	if len(byLogin) == 0 {
		return []GitHubContributorStat{}, 0
	}
	out := make([]GitHubContributorStat, 0, len(byLogin))
	total := 0
	for _, item := range byLogin {
		total += item.Commits
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Commits != out[j].Commits {
			return out[i].Commits > out[j].Commits
		}
		return out[i].Login < out[j].Login
	})
	if total > 0 {
		for i := range out {
			out[i].Percentage = math.Round(float64(out[i].Commits)*1000.0/float64(total)) / 10.0
		}
	}
	return out, total
}

func sanitizeAvatarURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 512 {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "https" || u.Host != StatsAvatarHost || u.User != nil {
		return ""
	}
	if u.Path == "" || strings.Contains(u.Path, "..") {
		return ""
	}
	return u.String()
}

func sanitizeContributorType(raw string) string {
	switch strings.TrimSpace(raw) {
	case "User", "Bot":
		return strings.TrimSpace(raw)
	default:
		return ""
	}
}

// Snapshot is the server-side GitHub contributors cache for one repository.
type Snapshot struct {
	Repo         string
	Logins       []string
	Stats        []GitHubContributorStat
	TotalCommits int
	StatsSource  string
	ETag         string
	FetchedAt    time.Time
}

// Gist is the public gist ownership proof payload.
type Gist struct {
	Owner string
	Files []string
}

// GitHubLink is one active account ↔ GitHub login link.
type GitHubLink struct {
	AccountID string
	Login     string
}
