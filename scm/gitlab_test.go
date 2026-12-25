package scm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	gitlab "gitlab.com/gitlab-org/api/client-go"
)

func TestGitlabFilter_SCMData(t *testing.T) {
	enableSCMData(t)
	t.Setenv("GHORG_CLONE_WIKI", "true")

	projects := []*gitlab.Project{{
		ID:                7,
		Name:              "repo1",
		PathWithNamespace: "group/repo1",
		SSHURLToRepo:      "git@gitlab.com:group/repo1.git",
		HTTPURLToRepo:     "https://gitlab.com/group/repo1.git",
		Archived:          true,
		RunnersToken:      "secret-runners-token",
		WikiAccessLevel:   gitlab.EnabledAccessControl,
	}}

	repos := Gitlab{}.filter("group", projects)
	if len(repos) != 2 {
		t.Fatalf("Expected repo and wiki, got %d entries", len(repos))
	}

	for _, r := range repos {
		if strings.Contains(string(r.SCMData), "secret-runners-token") {
			t.Errorf("Expected runners_token to be blanked in scm data for %q, got %s", r.Path, r.SCMData)
		}
		data := scmDataMap(t, r)
		if data["path_with_namespace"] != "group/repo1" || data["archived"] != true {
			t.Errorf("Expected the GitLab project object for %q, got %s", r.Path, r.SCMData)
		}
	}

	if projects[0].RunnersToken != "secret-runners-token" {
		t.Errorf("Expected the project returned by the API to be left unchanged")
	}
}

func TestGitlabFilter_GroupRegexZeroWidthMatch(t *testing.T) {
	projects := []*gitlab.Project{
		{ID: 1, Name: "repo-one", PathWithNamespace: "group/repo-one"},
		{ID: 2, Name: "repo-two-", PathWithNamespace: "group/repo-two-"},
	}

	testCases := []struct {
		name     string
		envVar   string
		expected string
	}{
		{name: "match regex includes zero-width matches", envVar: "GHORG_GITLAB_GROUP_MATCH_REGEX", expected: "repo-one"},
		{name: "exclude regex excludes zero-width matches", envVar: "GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", expected: "repo-two-"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.envVar, `\b$`)

			repos := Gitlab{}.filter("group", projects)
			if len(repos) != 1 || repos[0].Name != tc.expected {
				names := []string{}
				for _, r := range repos {
					names = append(names, r.Name)
				}
				t.Errorf("Expected only %q, got %v", tc.expected, names)
			}
		})
	}
}

func TestGitlabGetOrgRepos_AllGroupsRegex(t *testing.T) {
	previous := gitLabAllGroups
	t.Cleanup(func() { gitLabAllGroups = previous })
	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")
	t.Setenv("GHORG_CLONE_WIKI", "false")
	t.Setenv("GHORG_CLONE_SNIPPETS", "false")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/groups", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"id":42,"full_path":"team-a"},{"id":43,"full_path":"sandbox"}]`)
	})
	mux.HandleFunc("/api/v4/groups/42/projects", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"path_with_namespace":"team-a/sub/app","ssh_url_to_repo":"git@example.org:team-a/sub/app.git"}]`)
	})
	mux.HandleFunc("/api/v4/groups/43/projects", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"path_with_namespace":"sandbox/demo","ssh_url_to_repo":"git@example.org:sandbox/demo.git"}]`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, match, exclude string
	}{
		{"include group", "^team", ""},
		{"include subgroup", "/sub/", ""},
		{"exclude group", "", "^sandbox"},
		{"ignore numeric ID", "", "^42$|^sandbox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", tc.match)
			t.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", tc.exclude)
			repos, err := Gitlab{Client: client}.GetOrgRepos("all-groups")
			if err != nil {
				t.Fatal(err)
			}
			if len(repos) != 1 || repos[0].Path != "team-a/sub/app" {
				t.Fatalf("expected only team-a/sub/app, got %v", repos)
			}
		})
	}
}

func TestGitlabGetSnippets_SCMData(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/api/v4/projects/7/snippets", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"id": 9, "title": "My Snippet", "project_id": 7, "visibility": "private", "web_url": "https://gitlab.com/group/repo1/-/snippets/9"}]`)
	})

	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("failed to create gitlab client: %v", err)
	}

	enableSCMData(t)
	t.Setenv("GHORG_CLONE_SNIPPETS", "true")
	t.Setenv("GHORG_CLONE_TYPE", "org")
	t.Setenv("GHORG_SCM_BASE_URL", "")

	cloneData := []Repo{{ID: "7", Name: "repo1", Path: "/repo1", CloneURL: "https://gitlab.com/group/repo1.git", URL: "https://gitlab.com/group/repo1.git"}}
	snippets, err := Gitlab{Client: client}.GetSnippets(cloneData, "group")
	if err != nil {
		t.Fatalf("GetSnippets failed: %v", err)
	}
	if len(snippets) != 1 {
		t.Fatalf("Expected 1 snippet, got %d", len(snippets))
	}

	data := scmDataMap(t, snippets[0])
	if data["id"] != float64(9) || data["visibility"] != "private" {
		t.Errorf("Expected the GitLab snippet object, got %s", snippets[0].SCMData)
	}
}

func TestGitlabGetUserRepos_Pagination(t *testing.T) {
	const pages = 3
	requests := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/users", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"id": 1, "username": "alice"}, {"id": 2, "username": "bob"}]`)
	})
	mux.HandleFunc("/api/v4/users/{user}/projects", func(w http.ResponseWriter, r *http.Request) {
		if requests++; requests > 2*pages {
			_, _ = fmt.Fprint(w, `[]`)
			return
		}
		user, page := r.PathValue("user"), r.URL.Query().Get("page")
		if page != fmt.Sprint(pages) {
			next, _ := strconv.Atoi(page)
			w.Header().Set("X-Next-Page", fmt.Sprint(next+1))
		}
		_, _ = fmt.Fprintf(w, `[{"id": 1, "name": "repo%[2]s", "path_with_namespace": "%[1]s/repo%[2]s"}]`, user, page)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("failed to create gitlab client: %v", err)
	}

	repos, err := Gitlab{Client: client}.GetUserRepos("all-users")
	if err != nil {
		t.Fatalf("GetUserRepos failed: %v", err)
	}
	got := []string{}
	for _, r := range repos {
		got = append(got, r.Path)
	}
	want := []string{"alice/repo1", "alice/repo2", "alice/repo3", "bob/repo1", "bob/repo2", "bob/repo3"}
	if !slices.Equal(got, want) {
		t.Errorf("Expected %v, got %v", want, got)
	}
}

func TestGitlabGetUserRepos_Error(t *testing.T) {
	requests := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/users/{user}/projects", func(w http.ResponseWriter, r *http.Request) {
		if requests++; requests > 1 {
			_, _ = fmt.Fprint(w, `[]`)
			return
		}
		http.Error(w, `{"message": "404 User Not Found"}`, http.StatusNotFound)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("failed to create gitlab client: %v", err)
	}

	if _, err := (Gitlab{Client: client}).GetUserRepos("alice"); err == nil {
		t.Error("Expected an error when the projects of a user cannot be listed")
	}
	if requests != 1 {
		t.Errorf("Expected 1 request, got %d", requests)
	}
}

func filterGitlabPaths(paths []string) []string {
	var projects []*gitlab.Project
	for _, path := range paths {
		projects = append(projects, &gitlab.Project{PathWithNamespace: path})
	}
	var matched []string
	for _, repo := range (Gitlab{}).filter("", projects) {
		matched = append(matched, repo.Path)
	}
	return matched
}

func TestFilterGitlabGroupByMatchRegex(t *testing.T) {
	testCases := []struct {
		name           string
		regex          string
		groups         []string
		expectedGroups []string
	}{
		{
			name:           "matches specific group names",
			regex:          "^(subgroup-a|subgroup-b)$",
			groups:         []string{"subgroup-a", "subgroup-b", "subgroup-c", "subgroup-d"},
			expectedGroups: []string{"subgroup-a", "subgroup-b"},
		},
		{
			name:           "matches groups with partial regex",
			regex:          "subgroup-a",
			groups:         []string{"subgroup-a", "subgroup-ab", "subgroup-b"},
			expectedGroups: []string{"subgroup-a", "subgroup-ab"},
		},
		{
			name:           "no matches returns empty",
			regex:          "^nonexistent$",
			groups:         []string{"subgroup-a", "subgroup-b"},
			expectedGroups: []string{},
		},
		{
			name:           "matches all groups",
			regex:          ".*",
			groups:         []string{"subgroup-a", "subgroup-b", "subgroup-c"},
			expectedGroups: []string{"subgroup-a", "subgroup-b", "subgroup-c"},
		},
		{
			name:           "case insensitive matching",
			regex:          "(?i:^SUBGROUP-A$)",
			groups:         []string{"subgroup-a", "subgroup-b", "Subgroup-A"},
			expectedGroups: []string{"subgroup-a", "Subgroup-A"},
		},
		{
			name:           "matches numeric paths",
			regex:          "^(123|456)$",
			groups:         []string{"123", "456", "789", "101"},
			expectedGroups: []string{"123", "456"},
		},
		{
			name:           "empty groups list",
			regex:          "anything",
			groups:         []string{},
			expectedGroups: []string{},
		},
		{
			name:           "matches groups with path-like names",
			regex:          "my-org/subgroup",
			groups:         []string{"my-org/subgroup-a", "my-org/subgroup-b", "other-org/group-c"},
			expectedGroups: []string{"my-org/subgroup-a", "my-org/subgroup-b"},
		},
		{
			name:           "includes zero-width matches",
			regex:          `\b$`,
			groups:         []string{"group-one", "group-two-"},
			expectedGroups: []string{"group-one"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", tc.regex)
			defer func() { _ = os.Unsetenv("GHORG_GITLAB_GROUP_MATCH_REGEX") }()

			result := filterGitlabPaths(tc.groups)
			if len(result) == 0 && len(tc.expectedGroups) == 0 {
				return // Both empty, test passes
			}
			if len(result) != len(tc.expectedGroups) {
				t.Errorf("Expected %d groups, got %d. Expected: %v, Got: %v",
					len(tc.expectedGroups), len(result), tc.expectedGroups, result)
				return
			}
			for i, group := range result {
				if group != tc.expectedGroups[i] {
					t.Errorf("Expected group at index %d to be %s, got %s", i, tc.expectedGroups[i], group)
				}
			}
		})
	}
}

func TestFilterGitlabGroupByExcludeMatchRegex(t *testing.T) {
	testCases := []struct {
		name           string
		regex          string
		groups         []string
		expectedGroups []string
	}{
		{
			name:           "excludes specific group names",
			regex:          "^(subgroup-a|subgroup-b)$",
			groups:         []string{"subgroup-a", "subgroup-b", "subgroup-c", "subgroup-d"},
			expectedGroups: []string{"subgroup-c", "subgroup-d"},
		},
		{
			name:           "no exclusions when nothing matches",
			regex:          "^nonexistent$",
			groups:         []string{"subgroup-a", "subgroup-b"},
			expectedGroups: []string{"subgroup-a", "subgroup-b"},
		},
		{
			name:           "excludes all groups",
			regex:          "subgroup",
			groups:         []string{"subgroup-a", "subgroup-b"},
			expectedGroups: []string{},
		},
		{
			name:           "empty groups list",
			regex:          "anything",
			groups:         []string{},
			expectedGroups: []string{},
		},
		{
			name:           "excludes zero-width matches",
			regex:          `\b$`,
			groups:         []string{"group-one", "group-two-"},
			expectedGroups: []string{"group-two-"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", tc.regex)
			defer func() { _ = os.Unsetenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX") }()

			result := filterGitlabPaths(tc.groups)
			if len(result) == 0 && len(tc.expectedGroups) == 0 {
				return // Both empty, test passes
			}
			if len(result) != len(tc.expectedGroups) {
				t.Errorf("Expected %d groups, got %d. Expected: %v, Got: %v",
					len(tc.expectedGroups), len(result), tc.expectedGroups, result)
				return
			}
			for i, group := range result {
				if group != tc.expectedGroups[i] {
					t.Errorf("Expected group at index %d to be %s, got %s", i, tc.expectedGroups[i], group)
				}
			}
		})
	}
}

func TestFilterGitlabGroupMatchAndExcludeCombined(t *testing.T) {
	// Test that match and exclude work together:
	// First include only matching, then exclude from those
	t.Run("match then exclude narrows results", func(t *testing.T) {
		groups := []string{"subgroup-a", "subgroup-b", "subgroup-c", "other-group"}

		// First apply match: include only subgroup-* groups
		_ = os.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", "^subgroup-")
		defer func() { _ = os.Unsetenv("GHORG_GITLAB_GROUP_MATCH_REGEX") }()

		// Then apply exclude: remove subgroup-c from the result
		_ = os.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", "^subgroup-c$")
		defer func() { _ = os.Unsetenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX") }()

		result := filterGitlabPaths(groups)

		expected := []string{"subgroup-a", "subgroup-b"}
		if len(result) != len(expected) {
			t.Errorf("Expected %d groups, got %d. Expected: %v, Got: %v",
				len(expected), len(result), expected, result)
			return
		}
		for i, group := range result {
			if group != expected[i] {
				t.Errorf("Expected group at index %d to be %s, got %s", i, expected[i], group)
			}
		}
	})
}

func TestFilterGitlabGroupMatchRegexWithAlternation(t *testing.T) {
	// This is the primary use case from the feature request:
	// User wants to include only 3 subgroups out of 20
	t.Run("include only 3 out of many subgroups using alternation", func(t *testing.T) {
		// Simulate 10 subgroups
		groups := []string{
			"subgroup-1", "subgroup-2", "subgroup-3", "subgroup-4", "subgroup-5",
			"subgroup-6", "subgroup-7", "subgroup-8", "subgroup-9", "subgroup-10",
		}

		// Include only 3 specific subgroups
		_ = os.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", "^(subgroup-2|subgroup-5|subgroup-8)$")
		defer func() { _ = os.Unsetenv("GHORG_GITLAB_GROUP_MATCH_REGEX") }()

		result := filterGitlabPaths(groups)

		expected := []string{"subgroup-2", "subgroup-5", "subgroup-8"}
		if len(result) != len(expected) {
			t.Errorf("Expected %d groups, got %d. Expected: %v, Got: %v",
				len(expected), len(result), expected, result)
			return
		}
		for i, group := range result {
			if group != expected[i] {
				t.Errorf("Expected group at index %d to be %s, got %s", i, expected[i], group)
			}
		}
	})
}
