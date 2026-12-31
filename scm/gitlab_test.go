package scm

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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
			t.Setenv("GHORG_CLONE_WIKI", "false")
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

func TestGitlabGetOrgRepos_AllGroupsLogsGroupPath(t *testing.T) {
	previous := gitLabAllGroups
	t.Cleanup(func() { gitLabAllGroups = previous })
	t.Setenv("GHORG_QUIET", "false")
	t.Setenv("GHORG_COLOR", "disabled")
	t.Setenv("GHORG_CLONE_SNIPPETS", "false")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/groups", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"id":42,"full_path":"team-a"}]`)
	})
	mux.HandleFunc("/api/v4/groups/42/projects", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[]`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() {
		if _, err := (Gitlab{Client: client}).GetOrgRepos("all-groups"); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "fetching repos for group: team-a (42)") {
		t.Errorf("Expected the group path and ID in the output, got %q", out)
	}
}

func TestGitlabGetTopLevelGroups_Pagination(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/groups", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		w.Header().Set("X-Total-Pages", "3")
		_, _ = fmt.Fprintf(w, `[{"id":%s,"full_path":"group-%s"}]`, page, page)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}

	groups, err := Gitlab{Client: client}.GetTopLevelGroups()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range groups {
		got = append(got, fmt.Sprintf("%d:%s", g.ID, g.FullPath))
	}
	expected := []string{"1:group-1", "2:group-2", "3:group-3"}
	if !slices.Equal(got, expected) {
		t.Errorf("Expected groups %v in page order, got %v", expected, got)
	}
}

// Above 10,000 records GitLab sends X-Next-Page but neither X-Total nor X-Total-Pages.
func TestGitlabGetTopLevelGroups_WithoutTotalPages(t *testing.T) {
	const pages = 3
	var requested []string
	failPage, repeatPage := "", ""
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/groups", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		requested = append(requested, page)
		if page == failPage {
			http.Error(w, `{"message": "403 Forbidden"}`, http.StatusForbidden)
			return
		}
		if page == repeatPage && len(requested) < 10 {
			w.Header().Set("X-Next-Page", page)
		} else if n, _ := strconv.Atoi(page); n < pages {
			w.Header().Set("X-Next-Page", strconv.Itoa(n+1))
		}
		_, _ = fmt.Fprintf(w, `[{"id":%[1]s,"full_path":"path-%[1]s"}]`, page)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	fetch := func() ([]string, error) {
		groups, err := Gitlab{Client: client}.GetTopLevelGroups()
		var paths []string
		for _, g := range groups {
			paths = append(paths, g.FullPath)
		}
		return paths, err
	}

	got, err := fetch()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"path-1", "path-2", "path-3"}; !slices.Equal(got, want) {
		t.Errorf("Expected %v, got %v", want, got)
	}
	if want := []string{"1", "2", "3"}; !slices.Equal(requested, want) {
		t.Errorf("Expected requests for pages %v, got %v", want, requested)
	}

	// --prune would delete the clones missing from a partial list
	failPage = "3"
	if got, err := fetch(); err == nil || len(got) != 0 {
		t.Errorf("Expected an error and no partial list when a page fails, got %v, %v", got, err)
	}

	requested, failPage, repeatPage = nil, "", "2"
	if got, err := fetch(); err == nil || len(got) != 0 {
		t.Errorf("Expected an error when X-Next-Page repeats a page, got %v, %v", got, err)
	}
	if want := []string{"1", "2"}; !slices.Equal(requested, want) {
		t.Errorf("Expected requests for pages %v, got %v", want, requested)
	}
}

// Above 10,000 projects GitLab sends X-Next-Page but no page count, so ghorg lists the projects again with keyset
// pagination. Each keyset page starts after the last id seen, and GitLab names the next page in the Link header.
func TestGitlabGetGroupRepos_KeysetWithoutTotalPages(t *testing.T) {
	t.Setenv("GHORG_CLONE_WIKI", "false")
	const projects = 3
	var requested []url.Values
	failAfter, repeatAfter, ignoreKeyset := -1, -1, false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/groups/team/projects", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		requested = append(requested, query)
		if query.Get("pagination") != "keyset" {
			// Offset page 1, newest project first
			w.Header().Set("X-Next-Page", "2")
			_, _ = fmt.Fprintf(w, `[{"id":%[1]d,"path_with_namespace":"path-%[1]d"}]`, projects)
			return
		}

		// Like GitLab, the next link repeats every query parameter of the request
		var prev int
		next := r.URL.Query()
		if ignoreKeyset {
			// Self-managed GitLab without the keyset_pagination_on_group_projects_api feature flag sends offset links
			page, _ := strconv.Atoi(query.Get("page"))
			prev = max(page, 1) - 1
			next.Set("page", strconv.Itoa(prev+2))
		} else {
			prev, _ = strconv.Atoi(query.Get("id_after"))
			next.Set("page", "1")
			next.Set("id_after", strconv.Itoa(prev+1))
		}
		if prev == failAfter {
			http.Error(w, `{"message": "403 Forbidden"}`, http.StatusForbidden)
			return
		}
		id := prev + 1
		if id < projects {
			if prev == repeatAfter && len(requested) < 10 {
				next = query
			}
			w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?%s>; rel="next"`, r.Host, r.URL.Path, next.Encode()))
		}
		_, _ = fmt.Fprintf(w, `[{"id":%[1]d,"path_with_namespace":"path-%[1]d"}]`, id)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	fetch := func() ([]string, error) {
		repos, err := Gitlab{Client: client}.GetGroupRepos("team")
		var paths []string
		for _, r := range repos {
			paths = append(paths, r.Path)
		}
		return paths, err
	}

	got, err := fetch()
	if err != nil {
		t.Fatal(err)
	}
	// The newest project, already on the offset page, is listed once
	if want := []string{"path-1", "path-2", "path-3"}; !slices.Equal(got, want) {
		t.Errorf("Expected %v, got %v", want, got)
	}
	if len(requested) != 1+projects {
		t.Fatalf("Expected %d requests, got %v", 1+projects, requested)
	}
	if requested[0].Get("page") != "1" || requested[0].Has("pagination") {
		t.Errorf("Expected the first request for offset page 1, got %v", requested[0])
	}
	for i, query := range requested[1:] {
		// GitLab only uses keyset pagination for a request without a page, or with page 1 and a cursor
		page, idAfter := "", ""
		if i > 0 {
			page, idAfter = "1", strconv.Itoa(i)
		}
		for key, want := range map[string]string{
			"pagination":        "keyset",
			"order_by":          "id",
			"sort":              "asc",
			"per_page":          strconv.Itoa(perPage),
			"include_subgroups": "true",
			"page":              page,
			"id_after":          idAfter,
		} {
			if got := query.Get(key); got != want {
				t.Errorf("Expected %s=%q in keyset request %d, got %q", key, want, i+1, got)
			}
		}
	}

	// --prune would delete the clones missing from a partial list
	requested, failAfter = nil, 2
	if got, err := fetch(); err == nil || len(got) != 0 {
		t.Errorf("Expected an error and no partial list when a keyset page fails, got %v, %v", got, err)
	}

	requested, failAfter, repeatAfter = nil, -1, 1
	if got, err := fetch(); err == nil || len(got) != 0 {
		t.Errorf("Expected an error when the Link header repeats a page, got %v, %v", got, err)
	}
	if len(requested) != 3 {
		t.Errorf("Expected 3 requests, got %v", requested)
	}

	// Self-managed GitLab ignores pagination=keyset unless the feature flag is on, and its offset links are followed
	requested, repeatAfter, ignoreKeyset = nil, -1, true
	got, err = fetch()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"path-1", "path-2", "path-3"}; !slices.Equal(got, want) {
		t.Errorf("Expected %v, got %v", want, got)
	}
	var pages []string
	for _, query := range requested[1:] {
		pages = append(pages, query.Get("page"))
	}
	if want := []string{"", "2", "3"}; !slices.Equal(pages, want) {
		t.Errorf("Expected offset links for pages %v to be followed, got %v", want, pages)
	}
}

// captureStdout returns everything fn writes to os.Stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()

	// Read while fn runs so a large write can't fill the pipe and block
	captured := make(chan string)
	go func() {
		data, _ := io.ReadAll(r)
		captured <- string(data)
	}()

	fn()
	_ = w.Close()
	return <-captured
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

func TestGitlabGetSnippets_FollowArchivedProject(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/api/v4/projects/7/snippets", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"id": 9, "title": "My Snippet", "project_id": 7, "web_url": "https://gitlab.com/group/repo1/-/snippets/9"}]`)
	})

	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("failed to create gitlab client: %v", err)
	}

	t.Setenv("GHORG_CLONE_SNIPPETS", "true")
	t.Setenv("GHORG_CLONE_TYPE", "org")
	t.Setenv("GHORG_SCM_BASE_URL", "")

	cloneData := []Repo{{ID: "7", Name: "repo1", Path: "/repo1", CloneURL: "https://gitlab.com/group/repo1.git", URL: "https://gitlab.com/group/repo1.git", IsArchived: true}}
	snippets, err := Gitlab{Client: client}.GetSnippets(cloneData, "group")
	if err != nil {
		t.Fatalf("GetSnippets failed: %v", err)
	}
	if len(snippets) != 1 || !snippets[0].IsArchived {
		t.Errorf("Expected the snippet of an archived project to be marked archived, got %+v", snippets)
	}
}

// A snippet made on a project carries the project's name so --match-prefix and
// the other name filters keep or drop the snippet with its project
func TestGitlabGetSnippets_RepoSnippetHasProjectName(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/api/v4/projects/7/snippets", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"id": 9, "title": "Deploy Notes", "project_id": 7, "web_url": "https://gitlab.com/group/api-core/-/snippets/9"}]`)
	})

	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("failed to create gitlab client: %v", err)
	}

	t.Setenv("GHORG_CLONE_SNIPPETS", "true")
	t.Setenv("GHORG_CLONE_TYPE", "org")
	t.Setenv("GHORG_SCM_BASE_URL", "")

	cloneData := []Repo{{ID: "7", Name: "api-core", Path: "/api-core", CloneURL: "https://gitlab.com/group/api-core.git", URL: "https://gitlab.com/group/api-core.git"}}
	snippets, err := Gitlab{Client: client}.GetSnippets(cloneData, "group")
	if err != nil {
		t.Fatalf("GetSnippets failed: %v", err)
	}
	if len(snippets) != 1 {
		t.Fatalf("Expected one snippet, got %+v", snippets)
	}
	if snippets[0].Name != "api-core" {
		t.Errorf("Expected the snippet Name to be its project's name api-core, got %q", snippets[0].Name)
	}
	if snippets[0].GitLabSnippetInfo.Title != "deploy-notes" {
		t.Errorf("Expected the snippet title to stay deploy-notes, got %q", snippets[0].GitLabSnippetInfo.Title)
	}
}

func TestGitlabGetSnippets_RootLevelBaseURLTrailingSlash(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/api/v4/snippets/all", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `[{"id": 1, "title": "Root", "web_url": "%s/-/snippets/1"}]`, server.URL)
	})

	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("failed to create gitlab client: %v", err)
	}

	t.Setenv("GHORG_CLONE_SNIPPETS", "true")
	t.Setenv("GHORG_CLONE_TYPE", "org")
	t.Setenv("GHORG_CLONE_PROTOCOL", "https")
	t.Setenv("GHORG_GITLAB_TOKEN", "token")
	// the form the url has after it is read from conf.yaml
	t.Setenv("GHORG_SCM_BASE_URL", server.URL+"/")

	snippets, err := Gitlab{Client: client}.GetSnippets(nil, "all-groups")
	if err != nil {
		t.Fatalf("GetSnippets failed: %v", err)
	}
	if len(snippets) != 1 || !snippets[0].IsGitLabRootLevelSnippet {
		t.Fatalf("Expected the root level snippet, got %+v", snippets)
	}
	// A root level snippet has no project, so name filters match its title
	if snippets[0].Name != "root" {
		t.Errorf("Expected the root level snippet Name to be its title root, got %q", snippets[0].Name)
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

// filterGitlabPaths runs filter() over projects with the given paths and
// returns the paths it keeps. GitLab returns PathWithNamespace with the full
// namespace, such as "top/subgroup/project", so pass paths in that form.
func filterGitlabPaths(t *testing.T, paths []string) []string {
	t.Helper()
	// filter() reads these too. Pin them so the caller's environment cannot
	// add wiki entries or drop projects.
	t.Setenv("GHORG_CLONE_WIKI", "false")
	t.Setenv("GHORG_SKIP_ARCHIVED", "false")
	t.Setenv("GHORG_SKIP_FORKS", "false")
	t.Setenv("GHORG_TOPICS", "")

	var projects []*gitlab.Project
	for _, path := range paths {
		projects = append(projects, &gitlab.Project{PathWithNamespace: path})
	}
	matched := []string{}
	for _, repo := range (Gitlab{}).filter("", projects) {
		matched = append(matched, repo.Path)
	}
	return matched
}

// gitlabRegexTestPaths are project paths as GitLab returns them.
var gitlabRegexTestPaths = []string{
	"top/subgroup-a/app",
	"top/subgroup-ab/api",
	"top/subgroup-b/nested/web",
	"top/Subgroup-A/tool",
	"other/subgroup-a/lib",
}

func TestGitlabFilter_GroupMatchRegex(t *testing.T) {
	testCases := []struct {
		name     string
		regex    string
		expected []string
	}{
		{
			name:     "matches subgroups by path segment",
			regex:    "/(subgroup-a|subgroup-b)/",
			expected: []string{"top/subgroup-a/app", "top/subgroup-b/nested/web", "other/subgroup-a/lib"},
		},
		{
			name:     "matches a top level group",
			regex:    "^top/",
			expected: []string{"top/subgroup-a/app", "top/subgroup-ab/api", "top/subgroup-b/nested/web", "top/Subgroup-A/tool"},
		},
		{
			name:     "unanchored regex matches partial names",
			regex:    "subgroup-a",
			expected: []string{"top/subgroup-a/app", "top/subgroup-ab/api", "other/subgroup-a/lib"},
		},
		{
			name:     "case insensitive matching",
			regex:    "(?i)/subgroup-a/",
			expected: []string{"top/subgroup-a/app", "top/Subgroup-A/tool", "other/subgroup-a/lib"},
		},
		{
			name:     "matches all projects",
			regex:    ".*",
			expected: gitlabRegexTestPaths,
		},
		{
			name:     "no matches returns empty",
			regex:    "^nonexistent/",
			expected: []string{},
		},
		{
			// The regex sees the full project path, so a group name anchored
			// with $ never matches. Users need ^top/ or /subgroup-a/ instead.
			name:     "group name anchored with $ matches nothing",
			regex:    "^(top|subgroup-a)$",
			expected: []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", tc.regex)
			t.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", "")

			if result := filterGitlabPaths(t, gitlabRegexTestPaths); !slices.Equal(result, tc.expected) {
				t.Errorf("Expected %v, got %v", tc.expected, result)
			}
		})
	}
}

func TestGitlabFilter_GroupExcludeMatchRegex(t *testing.T) {
	testCases := []struct {
		name     string
		regex    string
		expected []string
	}{
		{
			name:     "excludes subgroups by path segment",
			regex:    "/(subgroup-a|subgroup-b)/",
			expected: []string{"top/subgroup-ab/api", "top/Subgroup-A/tool"},
		},
		{
			name:     "excludes a top level group",
			regex:    "^other/",
			expected: []string{"top/subgroup-a/app", "top/subgroup-ab/api", "top/subgroup-b/nested/web", "top/Subgroup-A/tool"},
		},
		{
			name:     "no exclusions when nothing matches",
			regex:    "^nonexistent/",
			expected: gitlabRegexTestPaths,
		},
		{
			name:     "excludes all projects",
			regex:    "(?i)subgroup",
			expected: []string{},
		},
		{
			name:     "group name anchored with $ excludes nothing",
			regex:    "^(top|subgroup-a)$",
			expected: gitlabRegexTestPaths,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", "")
			t.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", tc.regex)

			if result := filterGitlabPaths(t, gitlabRegexTestPaths); !slices.Equal(result, tc.expected) {
				t.Errorf("Expected %v, got %v", tc.expected, result)
			}
		})
	}
}

func TestGitlabFilter_GroupMatchAndExcludeCombined(t *testing.T) {
	// A project is kept when its path matches the match regex and does not
	// match the exclude regex.
	t.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", "^top/")
	t.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", "/subgroup-b/")

	expected := []string{"top/subgroup-a/app", "top/subgroup-ab/api", "top/Subgroup-A/tool"}
	if result := filterGitlabPaths(t, gitlabRegexTestPaths); !slices.Equal(result, expected) {
		t.Errorf("Expected %v, got %v", expected, result)
	}
}

func TestGitlabFilter_GroupMatchRegexWithAlternation(t *testing.T) {
	// The use case from https://github.com/gabrie30/ghorg/issues/615: clone only
	// 3 of many subgroups. Each name is wrapped in slashes so that subgroup-2
	// does not also match subgroup-20.
	var paths []string
	for i := 1; i <= 20; i++ {
		paths = append(paths, fmt.Sprintf("top/subgroup-%d/app", i))
	}
	t.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", "/(subgroup-2|subgroup-5|subgroup-8)/")
	t.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", "")

	expected := []string{"top/subgroup-2/app", "top/subgroup-5/app", "top/subgroup-8/app"}
	if result := filterGitlabPaths(t, paths); !slices.Equal(result, expected) {
		t.Errorf("Expected %v, got %v", expected, result)
	}
}

func TestGitlabCreateRepoSnippetCloneURL(t *testing.T) {
	tests := []struct {
		protocol string
		repoURL  string
		want     string
	}{
		{"ssh", "git@gitlab.com:group/repo.git", "git@gitlab.com:group/repo/snippets/9.git"},
		{"ssh", "ssh://git@gitlab.example.com:2222/group/repo.git", "ssh://git@gitlab.example.com:2222/group/repo/snippets/9.git"},
		{"https", "https://gitlab.com/user/user.gitlab.io.git", "https://gitlab.com/user/user.gitlab.io/snippets/9.git"},
		{"https", "https://code.gitlab.example.com/group/repo.git", "https://code.gitlab.example.com/group/repo/snippets/9.git"},
	}

	for _, tt := range tests {
		t.Setenv("GHORG_CLONE_PROTOCOL", tt.protocol)
		t.Setenv("GHORG_SSH_HOSTNAME", "")
		t.Setenv("GHORG_INSECURE_GITLAB_CLIENT", "")

		if got := (Gitlab{}).createRepoSnippetCloneURL(tt.repoURL, "9"); got != tt.want {
			t.Errorf("createRepoSnippetCloneURL(%q) = %q, want %q", tt.repoURL, got, tt.want)
		}
	}
}

func TestGitlabGetSnippets_NetworkErrorSkipsProject(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()

	client, err := gitlab.NewClient("token", gitlab.WithBaseURL(server.URL), gitlab.WithCustomRetryMax(0))
	if err != nil {
		t.Fatalf("failed to create gitlab client: %v", err)
	}

	t.Setenv("GHORG_CLONE_SNIPPETS", "true")
	t.Setenv("GHORG_CLONE_TYPE", "org")
	t.Setenv("GHORG_SCM_BASE_URL", "")

	cloneData := []Repo{{ID: "7", Name: "repo1", Path: "/repo1", CloneURL: "https://gitlab.com/group/repo1.git", URL: "https://gitlab.com/group/repo1.git"}}
	snippets, err := Gitlab{Client: client}.GetSnippets(cloneData, "group")
	if err != nil {
		t.Fatalf("GetSnippets failed: %v", err)
	}
	if len(snippets) != 0 {
		t.Fatalf("Expected no snippets, got %d", len(snippets))
	}
}
