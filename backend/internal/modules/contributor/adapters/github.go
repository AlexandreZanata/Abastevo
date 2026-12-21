// Package adapters owns the contributor GitHub client and PostgreSQL store.
package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/contributor/domain"
)

var (
	ErrGitHubUnavailable = errors.New("contributor: github unavailable")
	ErrGitHubNotFound    = errors.New("contributor: github not found")
)

const (
	githubTimeout     = 5 * time.Second
	githubMaxResponse = 1 << 20
	githubMaxPages    = 20
)

type GitHubClient struct {
	BaseURL string
	Repo    string
	Token   string
	Client  *http.Client
}

func NewGitHubClient(repo, token string) *GitHubClient {
	return &GitHubClient{
		BaseURL: "https://api.github.com",
		Repo:    repo,
		Token:   token,
		Client:  &http.Client{Timeout: githubTimeout},
	}
}

func (c *GitHubClient) get(ctx context.Context, path string) ([]byte, int, error) {
	raw, _, status, err := c.getWithHeaders(ctx, path)
	return raw, status, err
}

func (c *GitHubClient) getWithHeaders(ctx context.Context, path string) ([]byte, http.Header, int, error) {
	if c == nil || c.Client == nil || c.Repo == "" {
		return nil, nil, 0, ErrGitHubUnavailable
	}
	base := c.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path, nil)
	if err != nil {
		return nil, nil, 0, ErrGitHubUnavailable
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "abastevo-contributor")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, nil, 0, ErrGitHubUnavailable
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, githubMaxResponse+1))
	if err != nil {
		return nil, resp.Header, resp.StatusCode, ErrGitHubUnavailable
	}
	if len(raw) > githubMaxResponse {
		return nil, resp.Header, resp.StatusCode, ErrGitHubUnavailable
	}
	return raw, resp.Header, resp.StatusCode, nil
}

// Contributors returns all logins in repository order plus the response ETag
// of the first page. Pagination stops after a short page or the page cap.
func (c *GitHubClient) Contributors(ctx context.Context) ([]string, string, error) {
	if c == nil || c.Repo == "" {
		return nil, "", ErrGitHubUnavailable
	}
	var logins []string
	etag := ""
	for page := 1; page <= githubMaxPages; page++ {
		path := fmt.Sprintf("/repos/%s/contributors?per_page=100&page=%d", c.Repo, page)
		raw, headers, status, err := c.getWithHeaders(ctx, path)
		if err != nil {
			return nil, "", err
		}
		if page == 1 && headers != nil {
			etag = headers.Get("ETag")
		}
		if status == http.StatusNotFound {
			return nil, "", ErrGitHubNotFound
		}
		if status != http.StatusOK {
			return nil, "", ErrGitHubUnavailable
		}
		var rows []struct {
			Login string `json:"login"`
		}
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, "", ErrGitHubUnavailable
		}
		for _, row := range rows {
			if row.Login != "" {
				logins = append(logins, domain.NormalizeGitHubLogin(row.Login))
			}
		}
		if len(rows) < 100 {
			break
		}
	}
	return logins, etag, nil
}

// ContributorStats fetches repository contribution counts matching GitHub's
// Insights > Contributors graph (`/stats/contributors`). When GitHub returns
// 202 (still computing) or another non-200 response, it falls back to
// `/contributors` so the server still returns real commit totals.
func (c *GitHubClient) ContributorStats(ctx context.Context) ([]domain.GitHubContributorStat, string, string, error) {
	if c == nil || c.Repo == "" {
		return nil, "", "", ErrGitHubUnavailable
	}
	stats, etag, ok := c.fetchGraphStats(ctx)
	if ok {
		return stats, domain.StatsSourceGitHubStats, etag, nil
	}
	return c.fetchContributorsListStats(ctx)
}

func (c *GitHubClient) fetchGraphStats(ctx context.Context) ([]domain.GitHubContributorStat, string, bool) {
	raw, headers, status, err := c.getWithHeaders(ctx, fmt.Sprintf("/repos/%s/stats/contributors", c.Repo))
	if err != nil || status != http.StatusOK {
		return nil, "", false
	}
	var rows []struct {
		Total int `json:"total"`
		Weeks []struct {
			Additions int `json:"a"`
			Deletions int `json:"d"`
		} `json:"weeks"`
		Author *struct {
			Login     string `json:"login"`
			AvatarURL string `json:"avatar_url"`
			Type      string `json:"type"`
		} `json:"author"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) == 0 {
		return nil, "", false
	}
	parsed := make([]domain.GitHubContributorStat, 0, len(rows))
	for _, row := range rows {
		if row.Author == nil || row.Author.Login == "" || row.Total <= 0 {
			continue
		}
		additions, deletions := 0, 0
		for _, w := range row.Weeks {
			if w.Additions > 0 {
				additions += w.Additions
			}
			if w.Deletions > 0 {
				deletions += w.Deletions
			}
		}
		parsed = append(parsed, domain.GitHubContributorStat{
			Login:       row.Author.Login,
			DisplayName: row.Author.Login,
			AvatarURL:   row.Author.AvatarURL,
			Type:        row.Author.Type,
			Commits:     row.Total,
			Additions:   additions,
			Deletions:   deletions,
		})
	}
	computed, _ := domain.ComputeContributorStats(parsed)
	if len(computed) == 0 {
		return nil, "", false
	}
	etag := ""
	if headers != nil {
		etag = headers.Get("ETag")
	}
	return computed, etag, true
}

func (c *GitHubClient) fetchContributorsListStats(ctx context.Context) ([]domain.GitHubContributorStat, string, string, error) {
	var parsed []domain.GitHubContributorStat
	etag := ""
	for page := 1; page <= githubMaxPages; page++ {
		path := fmt.Sprintf("/repos/%s/contributors?per_page=100&page=%d", c.Repo, page)
		raw, headers, status, err := c.getWithHeaders(ctx, path)
		if err != nil {
			return nil, "", "", err
		}
		if page == 1 && headers != nil {
			etag = headers.Get("ETag")
		}
		if status == http.StatusNotFound {
			return nil, "", "", ErrGitHubNotFound
		}
		if status != http.StatusOK {
			return nil, "", "", ErrGitHubUnavailable
		}
		var rows []struct {
			Login         string `json:"login"`
			AvatarURL     string `json:"avatar_url"`
			Type          string `json:"type"`
			Contributions int    `json:"contributions"`
		}
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, "", "", ErrGitHubUnavailable
		}
		for _, row := range rows {
			if row.Login == "" || row.Contributions <= 0 {
				continue
			}
			parsed = append(parsed, domain.GitHubContributorStat{
				Login:       row.Login,
				DisplayName: row.Login,
				AvatarURL:   row.AvatarURL,
				Type:        row.Type,
				Commits:     row.Contributions,
			})
		}
		if len(rows) < 100 {
			break
		}
	}
	computed, _ := domain.ComputeContributorStats(parsed)
	return computed, domain.StatsSourceGitHubContributors, etag, nil
}

// Gist returns the owner login and every file content for one public gist.
func (c *GitHubClient) Gist(ctx context.Context, id string) (domain.Gist, error) {
	if strings.TrimSpace(id) == "" || strings.ContainsAny(id, "/?#") || len(id) > 128 {
		return domain.Gist{}, ErrGitHubNotFound
	}
	raw, status, err := c.get(ctx, "/gists/"+url.PathEscape(id))
	if err != nil {
		return domain.Gist{}, err
	}
	if status == http.StatusNotFound {
		return domain.Gist{}, ErrGitHubNotFound
	}
	if status != http.StatusOK {
		return domain.Gist{}, ErrGitHubUnavailable
	}
	var payload struct {
		Owner struct {
			Login string `json:"login"`
		} `json:"owner"`
		Files map[string]struct {
			Content string `json:"content"`
		} `json:"files"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return domain.Gist{}, ErrGitHubUnavailable
	}
	gist := domain.Gist{Owner: domain.NormalizeGitHubLogin(payload.Owner.Login)}
	for _, file := range payload.Files {
		gist.Files = append(gist.Files, file.Content)
	}
	return gist, nil
}
