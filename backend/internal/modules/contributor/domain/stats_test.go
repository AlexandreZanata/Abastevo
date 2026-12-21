package domain

import "testing"

func TestComputeContributorStats_PercentagesSortingAndValidation(t *testing.T) {
	stats, total := ComputeContributorStats([]GitHubContributorStat{
		{Login: "codex", DisplayName: "codex", AvatarURL: "https://avatars.githubusercontent.com/u/267193182?v=4", Type: "User", Commits: 37, Additions: 23381, Deletions: 976},
		{Login: "claude", DisplayName: "claude", AvatarURL: "https://evil.example/a.png", Type: "Bot", Commits: 739, Additions: 100, Deletions: 20},
		{Login: "AlexandreZanata", DisplayName: "AlexandreZanata", AvatarURL: "https://avatars.githubusercontent.com/u/163176324?v=4", Type: "User", Commits: 2500, Additions: 2000000, Deletions: 450000},
		{Login: "alexandrezanata", DisplayName: "alexandrezanata", Commits: 1, Additions: 5, Deletions: 1},
		{Login: "zero", Commits: 0},
		{Login: "bad/login", Commits: 100},
		{Login: "cred", AvatarURL: "https://user:pass@avatars.githubusercontent.com/u/1", Commits: 0},
		{Login: "http", DisplayName: "httpuser", AvatarURL: "http://avatars.githubusercontent.com/u/1", Type: "Admin", Commits: 0},
	})
	if total != 3277 {
		t.Fatalf("total=%d want 3277", total)
	}
	if len(stats) != 3 {
		t.Fatalf("len=%d want 3: %+v", len(stats), stats)
	}
	if stats[0].Login != "alexandrezanata" || stats[0].DisplayName != "AlexandreZanata" || stats[0].Commits != 2501 || stats[0].Percentage != 76.3 {
		t.Fatalf("first=%+v", stats[0])
	}
	if stats[0].GitHubURL != "https://github.com/AlexandreZanata" || stats[0].AvatarURL != "https://avatars.githubusercontent.com/u/163176324?v=4" {
		t.Fatalf("urls=%+v", stats[0])
	}
	if stats[1].Login != "claude" || stats[1].Percentage != 22.6 || stats[1].AvatarURL != "" || stats[1].Type != "Bot" {
		t.Fatalf("second=%+v", stats[1])
	}
	if stats[2].Login != "codex" || stats[2].Percentage != 1.1 || stats[2].Additions != 23381 || stats[2].Deletions != 976 {
		t.Fatalf("third=%+v", stats[2])
	}
}

func TestComputeContributorStats_Empty(t *testing.T) {
	stats, total := ComputeContributorStats(nil)
	if total != 0 || len(stats) != 0 {
		t.Fatalf("got stats=%+v total=%d", stats, total)
	}
}
