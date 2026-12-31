package scm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	ghpkg "github.com/google/go-github/v72/github"
)

const (
	// baseURLPath is a non-empty Client.BaseURL path to use during tests,
	// to ensure relative URLs are used for all endpoints.
	baseURLPath = "/api-v3"
)

func setup() (client *ghpkg.Client, mux *http.ServeMux, serverURL string, teardown func()) {
	// mux is the HTTP request multiplexer used with the test server.
	mux = http.NewServeMux()

	// We want to ensure that tests catch mistakes where the endpoint URL is
	// specified as absolute rather than relative. It only makes a difference
	// when there's a non-empty base URL path. So, use that.
	apiHandler := http.NewServeMux()
	apiHandler.Handle(baseURLPath+"/", http.StripPrefix(baseURLPath, mux))
	apiHandler.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprintln(os.Stderr, "FAIL: Client.BaseURL path prefix is not preserved in the request URL:")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "\t"+req.URL.String())
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "\tDid you accidentally use an absolute endpoint URL rather than relative?")
		fmt.Fprintln(os.Stderr, "\tSee https://github.com/google/go-github/issues/752 for information.")
		http.Error(w, "Client.BaseURL path prefix is not preserved in the request URL.", http.StatusInternalServerError)
	})

	// server is a test HTTP server used to provide mock API responses.
	server := httptest.NewServer(apiHandler)

	// client is the GitHub client being tested and is
	// configured to use test server.
	client = ghpkg.NewClient(nil)
	url, _ := url.Parse(server.URL + baseURLPath + "/")
	client.BaseURL = url
	client.UploadURL = url

	return client, mux, server.URL, server.Close
}

func TestGetUserReposStars(t *testing.T) {
	client, mux, _, teardown := setup()
	defer teardown()

	githubClient := Github{Client: client, perPage: 1}
	t.Setenv("GHORG_GITHUB_USER_OPTION", "stars")
	t.Setenv("GHORG_SKIP_ARCHIVED", "true")

	var sawPages []string
	var pagesMu sync.Mutex
	mux.HandleFunc("/users/octocat/starred", func(w http.ResponseWriter, r *http.Request) {
		pagesMu.Lock()
		sawPages = append(sawPages, r.URL.Query().Get("page"))
		pagesMu.Unlock()
		page := r.URL.Query().Get("page")
		if page == "" || page == "1" {
			w.Header().Set("Link", `<https://example.com/users/octocat/starred?page=2>; rel="next", <https://example.com/users/octocat/starred?page=2>; rel="last"`)
			_, _ = fmt.Fprint(w, `[{"repo":{"id":1,"name":"starred-one","clone_url":"https://example.com/starred-one","archived":false,"fork":false,"ssh_url":"git://example.com/starred-one"}}]`)
			return
		}
		_, _ = fmt.Fprint(w, `[
			{"repo":{"id":2,"name":"starred-two","clone_url":"https://example.com/starred-two","archived":false,"fork":false,"ssh_url":"git://example.com/starred-two"}},
			{"repo":{"id":3,"name":"starred-archived","clone_url":"https://example.com/starred-archived","archived":true,"fork":false,"ssh_url":"git://example.com/starred-archived"}}
		]`)
	})

	repos, err := githubClient.GetUserRepos("octocat")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 {
		t.Fatalf("got %d repos, want 2", len(repos))
	}
	if repos[0].Name != "starred-one" || repos[1].Name != "starred-two" {
		t.Fatalf("unexpected repos: %#v", repos)
	}
	if len(sawPages) != 2 {
		t.Fatalf("pages requested = %v, want 2", sawPages)
	}
}

// Starred repos from different owners can share a name, so each one keeps its owner in Path
func TestGetUserReposStarsKeepsOwnerInPath(t *testing.T) {
	client, mux, _, teardown := setup()
	defer teardown()

	githubClient := Github{Client: client, perPage: 100}
	for _, env := range []string{"GHORG_SKIP_ARCHIVED", "GHORG_SKIP_FORKS", "GHORG_TOPICS", "GHORG_GITHUB_FILTER_LANGUAGE", "GHORG_BRANCH", "GHORG_GITHUB_APP_PEM_PATH"} {
		t.Setenv(env, "")
	}
	t.Setenv("GHORG_GITHUB_USER_OPTION", "stars")
	t.Setenv("GHORG_CLONE_PROTOCOL", "https")
	t.Setenv("GHORG_CLONE_WIKI", "true")

	mux.HandleFunc("/users/octocat/starred", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"repo":{"id":1,"name":"dotfiles","owner":{"login":"alice"},"has_wiki":true,"clone_url":"https://example.com/alice/dotfiles.git","archived":false,"fork":false}},
			{"repo":{"id":2,"name":"dotfiles","owner":{"login":"bob"},"clone_url":"https://example.com/bob/dotfiles.git","archived":false,"fork":false}}
		]`)
	})

	repos, err := githubClient.GetUserRepos("octocat")
	if err != nil {
		t.Fatal(err)
	}

	want := []struct {
		path   string
		isWiki bool
	}{
		{"alice/dotfiles", false},
		{"alice/dotfiles.wiki", true},
		{"bob/dotfiles", false},
	}
	if len(repos) != len(want) {
		t.Fatalf("got %d repos, want %d: %+v", len(repos), len(want), repos)
	}
	for i, w := range want {
		r := repos[i]
		if r.Path != w.path || r.IsWiki != w.isWiki || !r.IsGitHubStar {
			t.Errorf("repo %d: got Path=%q IsWiki=%v IsGitHubStar=%v, want Path=%q IsWiki=%v IsGitHubStar=true", i, r.Path, r.IsWiki, r.IsGitHubStar, w.path, w.isWiki)
		}
		// Name stays the repo name, --match-regex and --match-prefix match it
		if r.Name != "dotfiles" {
			t.Errorf("repo %d: got Name=%q, want dotfiles", i, r.Name)
		}
	}

	// Repos that are not starred keep a Path without the owner
	name, owner, cloneURL := "dotfiles", "alice", "https://example.com/alice/dotfiles.git"
	archived, fork := false, false
	own := githubClient.filter([]*ghpkg.Repository{{Name: &name, Owner: &ghpkg.User{Login: &owner}, CloneURL: &cloneURL, Archived: &archived, Fork: &fork}})
	if len(own) != 1 || own[0].Path != "dotfiles" || own[0].IsGitHubStar {
		t.Errorf("filter() of a repo that is not starred: got %+v, want Path=dotfiles and IsGitHubStar=false", own)
	}
}

func TestGetUserReposAddsOwnerToSharedNames(t *testing.T) {
	client, mux, _, teardown := setup()
	defer teardown()

	githubClient := Github{Client: client, perPage: 100}
	for _, env := range []string{"GHORG_SKIP_ARCHIVED", "GHORG_SKIP_FORKS", "GHORG_TOPICS", "GHORG_GITHUB_FILTER_LANGUAGE", "GHORG_BRANCH", "GHORG_GITHUB_APP_PEM_PATH"} {
		t.Setenv(env, "")
	}
	t.Setenv("GHORG_GITHUB_USER_OPTION", "all")
	t.Setenv("GHORG_CLONE_PROTOCOL", "https")
	t.Setenv("GHORG_CLONE_WIKI", "true")

	mux.HandleFunc("/users/octocat/repos", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"name":"tools","owner":{"login":"alice","type":"User"},"has_wiki":true,"clone_url":"https://example.com/alice/tools.git"},
			{"name":"docs","owner":{"login":"alice","type":"User"},"clone_url":"https://example.com/alice/docs.git"},
			{"name":"docs","owner":{"login":"alice","type":"User"},"clone_url":"https://example.com/alice/docs.git"},
			{"name":"tools","owner":{"login":"bob","type":"User"},"clone_url":"https://example.com/bob/tools.git"}
		]`)
	})

	repos, err := githubClient.GetUserRepos("octocat")
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"alice/tools", "alice/tools.wiki", "docs", "docs", "bob/tools"}
	if len(repos) != len(want) {
		t.Fatalf("got %d repos, want %d: %+v", len(repos), len(want), repos)
	}
	for i, repo := range repos {
		if repo.Path != want[i] {
			t.Errorf("repo %d: got Path %q, want %q", i, repo.Path, want[i])
		}
	}
}

func TestGetOrgRepos(t *testing.T) {
	client, mux, _, teardown := setup()

	github := Github{Client: client}

	defer teardown()

	mux.HandleFunc("/orgs/testorg/repos", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"id":1, "clone_url": "https://example.com", "name": "foobar1", "language": "Go", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":2, "clone_url": "https://example.com", "name": "foobar2", "language": "Rust", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":3, "clone_url": "https://example.com", "name": "foobar3", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":4, "clone_url": "https://example.com", "name": "foobar4", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":5, "clone_url": "https://example.com", "name": "foobar5", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":6, "clone_url": "https://example.com", "name": "foobar6", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":7, "clone_url": "https://example.com", "name": "foobar7", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":8, "clone_url": "https://example.com", "name": "tp-foobar8", "archived": false, "fork": false, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":9, "clone_url": "https://example.com", "name": "tp-foobar9", "archived": false, "fork": true, "topics": ["a","b","c"], "ssh_url": "git://example.com"},
			{"id":10, "clone_url": "https://example.com", "name": "tp-foobar10", "archived": true, "fork": false, "topics": ["test-topic"], "ssh_url": "httgitps://example.com"}
			]`)
	})

	t.Run("Should return all repos", func(tt *testing.T) {

		resp, err := github.GetOrgRepos("testorg")

		if err != nil {
			t.Fatal(err)
		}

		want := 10
		got := len(resp)
		if want != got {
			tt.Errorf("Expected %v repo, got: %v", want, got)
		}

	})

	t.Run("Should skip archived repos when env is set", func(tt *testing.T) {
		_ = os.Setenv("GHORG_SKIP_ARCHIVED", "true")
		resp, err := github.GetOrgRepos("testorg")

		if err != nil {
			t.Fatal(err)
		}
		want := 9
		got := len(resp)
		if want != got {
			tt.Errorf("Expected %v repo, got: %v", want, got)
		}
		_ = os.Setenv("GHORG_SKIP_ARCHIVED", "")

	})

	t.Run("Should skip forked repos when env is set", func(tt *testing.T) {
		_ = os.Setenv("GHORG_SKIP_FORKS", "true")
		resp, err := github.GetOrgRepos("testorg")

		if err != nil {
			t.Fatal(err)
		}
		want := 9
		got := len(resp)
		if want != got {
			tt.Errorf("Expected %v repo, got: %v", want, got)
		}
		_ = os.Setenv("GHORG_SKIP_FORKS", "")

	})

	t.Run("Find all repos with specific topic set", func(tt *testing.T) {
		_ = os.Setenv("GHORG_TOPICS", "test-topic")
		resp, err := github.GetOrgRepos("testorg")

		if err != nil {
			t.Fatal(err)
		}
		want := 1
		got := len(resp)
		if want != got {
			tt.Errorf("Expected %v repo, got: %v", want, got)
		}
		_ = os.Setenv("GHORG_TOPICS", "")
	})

	t.Run("Find all repos with a listed language when the list has spaces", func(tt *testing.T) {
		_ = os.Setenv("GHORG_GITHUB_FILTER_LANGUAGE", "go, rust,")
		resp, err := github.GetOrgRepos("testorg")

		if err != nil {
			t.Fatal(err)
		}
		want := 2
		got := len(resp)
		if want != got {
			tt.Errorf("Expected %v repo, got: %v", want, got)
		}
		_ = os.Setenv("GHORG_GITHUB_FILTER_LANGUAGE", "")
	})

	t.Run("Should not filter by language when the list has only commas and spaces", func(tt *testing.T) {
		_ = os.Setenv("GHORG_GITHUB_FILTER_LANGUAGE", " , ")
		resp, err := github.GetOrgRepos("testorg")

		if err != nil {
			t.Fatal(err)
		}
		want := 10
		got := len(resp)
		if want != got {
			tt.Errorf("Expected %v repo, got: %v", want, got)
		}
		_ = os.Setenv("GHORG_GITHUB_FILTER_LANGUAGE", "")
	})
}

func TestGetOrgRepos_SCMData(t *testing.T) {
	client, mux, _, teardown := setup()
	defer teardown()

	github := Github{Client: client}

	mux.HandleFunc("/orgs/scmdataorg/repos", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"id":1, "name": "repo1", "size": 3, "archived": false, "has_wiki": true, "clone_url": "https://example.com/repo1.git", "ssh_url": "git@example.com:scmdataorg/repo1.git"}
			]`)
	})

	t.Run("Should not include scm data by default", func(tt *testing.T) {
		resp, err := github.GetOrgRepos("scmdataorg")
		if err != nil {
			tt.Fatal(err)
		}
		if resp[0].SCMData != nil {
			tt.Errorf("Expected no scm data, got %s", resp[0].SCMData)
		}
	})

	t.Run("Should include the repo object for repos and their wikis when enabled", func(tt *testing.T) {
		enableSCMData(tt)
		tt.Setenv("GHORG_CLONE_WIKI", "true")

		resp, err := github.GetOrgRepos("scmdataorg")
		if err != nil {
			tt.Fatal(err)
		}
		if len(resp) != 2 {
			tt.Fatalf("Expected repo and wiki, got %d entries", len(resp))
		}

		for _, r := range resp {
			data := scmDataMap(tt, r)
			if data["name"] != "repo1" || data["size"] != float64(3) || data["archived"] != false {
				tt.Errorf("Expected the GitHub repo object for %q, got %s", r.Path, r.SCMData)
			}
		}
	})
}

func TestGetUserRepos_EnterpriseBaseURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/user", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"login":"token-owner"}`)
	})
	mux.HandleFunc("/api/v3/users/octocat/repos", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[{"name":"hello","ssh_url":"git@ghe.example.com:octocat/hello.git","owner":{"type":"User"}}]`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	for _, env := range []string{
		"GHORG_GITHUB_TOKEN", "GHORG_GITHUB_APP_PEM_PATH", "GHORG_GITHUB_TOKEN_FROM_GITHUB_APP",
		"GHORG_GITHUB_USER_OPTION", "GHORG_GITHUB_FILTER_LANGUAGE", "GHORG_TOPICS", "GHORG_SKIP_ARCHIVED",
		"GHORG_SKIP_FORKS", "GHORG_CLONE_WIKI", "GHORG_BRANCH", "GHORG_SSH_HOSTNAME",
	} {
		t.Setenv(env, "")
	}
	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")
	// the URL of the instance, without /api/v3, as in `ghorg examples github`
	t.Setenv("GHORG_SCM_BASE_URL", server.URL)

	originalTokenUsername := tokenUsername
	defer func() { tokenUsername = originalTokenUsername }()

	client, err := Github{}.NewClient()
	if err != nil {
		t.Fatal(err)
	}

	repos, err := client.GetUserRepos("octocat")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].Name != "hello" {
		t.Errorf("expected the repo hello, got %+v", repos)
	}
}

func TestFilterGists_SCMData(t *testing.T) {
	enableSCMData(t)

	gists := []*ghpkg.Gist{{
		ID:          ghpkg.Ptr("abc123"),
		Description: ghpkg.Ptr("my gist"),
		GitPullURL:  ghpkg.Ptr("https://gist.github.com/abc123.git"),
	}}

	repos := Github{}.filterGists(gists)
	if len(repos) != 1 {
		t.Fatalf("Expected 1 gist, got %d", len(repos))
	}

	data := scmDataMap(t, repos[0])
	if data["id"] != "abc123" || data["description"] != "my gist" {
		t.Errorf("Expected the GitHub gist object, got %s", repos[0].SCMData)
	}
}

func TestGetUserGists(t *testing.T) {
	client, mux, _, teardown := setup()

	github := Github{Client: client}

	defer teardown()

	mux.HandleFunc("/users/testuser/gists", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"id":"abc123", "git_pull_url": "https://gist.github.com/abc123.git", "public": true, "files": {"foobar.md": {"filename": "foobar.md"}}},
			{"id":"def456", "git_pull_url": "https://gist.github.com/def456.git", "public": true, "files": {"script.sh": {"filename": "script.sh"}}},
			{"id":"ghi789", "git_pull_url": "https://gist.github.com/ghi789.git", "public": false, "files": {"README.txt": {"filename": "README.txt"}}}
		]`)
	})

	t.Run("Should return all gists with HTTPS protocol", func(tt *testing.T) {
		_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
		_ = os.Setenv("GHORG_GITHUB_TOKEN", "testtoken")

		resp, err := github.GetUserGists("testuser")

		if err != nil {
			tt.Fatal(err)
		}

		want := 3
		got := len(resp)
		if want != got {
			tt.Errorf("Expected %v gists, got: %v", want, got)
		}

		for _, repo := range resp {
			if !repo.IsGitHubGist {
				tt.Errorf("Expected IsGitHubGist to be true for gist %s", repo.Name)
			}
		}

		_ = os.Unsetenv("GHORG_CLONE_PROTOCOL")
		_ = os.Unsetenv("GHORG_GITHUB_TOKEN")
	})

	t.Run("Should use filename without extension as folder name", func(tt *testing.T) {
		_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
		_ = os.Setenv("GHORG_GITHUB_TOKEN", "testtoken")

		resp, err := github.GetUserGists("testuser")
		if err != nil {
			tt.Fatal(err)
		}

		// Build a map of ID→Name for easy lookup
		names := make(map[string]string)
		for _, repo := range resp {
			names[repo.ID] = repo.Name
		}

		tests := []struct{ id, wantName string }{
			{"abc123", "foobar"}, // foobar.md  → foobar
			{"def456", "script"}, // script.sh  → script
			{"ghi789", "readme"}, // README.txt → readme (lowercased)
		}
		for _, tc := range tests {
			if got := names[tc.id]; got != tc.wantName {
				tt.Errorf("gist %s: expected folder name %q, got %q", tc.id, tc.wantName, got)
			}
		}

		_ = os.Unsetenv("GHORG_CLONE_PROTOCOL")
		_ = os.Unsetenv("GHORG_GITHUB_TOKEN")
	})

	t.Run("Should set correct clone branch for gists", func(tt *testing.T) {
		_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
		_ = os.Setenv("GHORG_GITHUB_TOKEN", "testtoken")

		resp, err := github.GetUserGists("testuser")

		if err != nil {
			tt.Fatal(err)
		}

		// When GHORG_BRANCH is not set, gists default to "master"
		for _, repo := range resp {
			if repo.CloneBranch != "master" {
				tt.Errorf("Expected CloneBranch to be 'master' when GHORG_BRANCH is unset, got: %s", repo.CloneBranch)
			}
		}

		_ = os.Unsetenv("GHORG_CLONE_PROTOCOL")
		_ = os.Unsetenv("GHORG_GITHUB_TOKEN")
	})

	t.Run("Should respect GHORG_BRANCH for gists", func(tt *testing.T) {
		_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
		_ = os.Setenv("GHORG_GITHUB_TOKEN", "testtoken")
		_ = os.Setenv("GHORG_BRANCH", "main")

		resp, err := github.GetUserGists("testuser")

		if err != nil {
			tt.Fatal(err)
		}

		for _, repo := range resp {
			if repo.CloneBranch != "main" {
				tt.Errorf("Expected CloneBranch to be 'main', got: %s", repo.CloneBranch)
			}
		}

		_ = os.Unsetenv("GHORG_CLONE_PROTOCOL")
		_ = os.Unsetenv("GHORG_GITHUB_TOKEN")
		_ = os.Unsetenv("GHORG_BRANCH")
	})
}

func TestGistFolderName(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	tests := []struct {
		name     string
		gist     *ghpkg.Gist
		wantName string
	}{
		{
			name:     "single file with extension",
			gist:     &ghpkg.Gist{ID: strPtr("id1"), Files: map[ghpkg.GistFilename]ghpkg.GistFile{"foobar.md": {}}},
			wantName: "foobar",
		},
		{
			name:     "uppercase extension is lowercased",
			gist:     &ghpkg.Gist{ID: strPtr("id2"), Files: map[ghpkg.GistFilename]ghpkg.GistFile{"README.txt": {}}},
			wantName: "readme",
		},
		{
			name:     "no extension",
			gist:     &ghpkg.Gist{ID: strPtr("id3"), Files: map[ghpkg.GistFilename]ghpkg.GistFile{"Makefile": {}}},
			wantName: "makefile",
		},
		{
			name:     "multiple files uses first alphabetically",
			gist:     &ghpkg.Gist{ID: strPtr("id4"), Files: map[ghpkg.GistFilename]ghpkg.GistFile{"zebra.go": {}, "alpha.go": {}, "middle.go": {}}},
			wantName: "alpha",
		},
		{
			name:     "no files falls back to gist id",
			gist:     &ghpkg.Gist{ID: strPtr("abc999"), Files: map[ghpkg.GistFilename]ghpkg.GistFile{}},
			wantName: "abc999",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(tt *testing.T) {
			got := gistFolderName(tc.gist)
			if got != tc.wantName {
				tt.Errorf("gistFolderName: expected %q, got %q", tc.wantName, got)
			}
		})
	}
}

func TestFilterGistsCollisions(t *testing.T) {
	client, mux, _, teardown := setup()
	gh := Github{Client: client}
	defer teardown()

	// Two gists share the same derived folder name ("foobar")
	mux.HandleFunc("/users/collisionuser/gists", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"id":"aaa111", "git_pull_url": "https://gist.github.com/aaa111.git", "files": {"foobar.md": {"filename": "foobar.md"}}},
			{"id":"bbb222", "git_pull_url": "https://gist.github.com/bbb222.git", "files": {"foobar.sh": {"filename": "foobar.sh"}}},
			{"id":"ccc333", "git_pull_url": "https://gist.github.com/ccc333.git", "files": {"unique.py": {"filename": "unique.py"}}}
		]`)
	})

	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	_ = os.Setenv("GHORG_GITHUB_TOKEN", "testtoken")
	defer func() {
		_ = os.Unsetenv("GHORG_CLONE_PROTOCOL")
		_ = os.Unsetenv("GHORG_GITHUB_TOKEN")
	}()

	resp, err := gh.GetUserGists("collisionuser")
	if err != nil {
		t.Fatal(err)
	}

	if len(resp) != 3 {
		t.Fatalf("Expected 3 repos, got %d", len(resp))
	}

	names := make(map[string]string) // id → Name
	for _, repo := range resp {
		names[repo.ID] = repo.Name
	}

	// Both "foobar.md" and "foobar.sh" collide on "foobar", so both get the gist ID appended
	if got := names["aaa111"]; got != "foobar-aaa111" {
		t.Errorf("aaa111: expected 'foobar-aaa111', got %q", got)
	}
	if got := names["bbb222"]; got != "foobar-bbb222" {
		t.Errorf("bbb222: expected 'foobar-bbb222', got %q", got)
	}
	// No collision for "unique"
	if got := names["ccc333"]; got != "unique" {
		t.Errorf("ccc333: expected 'unique', got %q", got)
	}
}

func TestGetOrgRepos_MultiPageRespectsListConcurrency(t *testing.T) {
	mux := http.NewServeMux()
	var mu sync.Mutex
	inFlight, maxInFlight := 0, 0

	mux.HandleFunc("/orgs/conctest/repos", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inFlight++
		if inFlight > maxInFlight {
			maxInFlight = inFlight
		}
		mu.Unlock()
		defer func() {
			mu.Lock()
			inFlight--
			mu.Unlock()
		}()

		time.Sleep(20 * time.Millisecond)

		page := r.URL.Query().Get("page")
		if page == "" {
			page = "1"
		}
		if page == "1" {
			per := r.URL.Query().Get("per_page")
			if per == "" {
				per = "100"
			}
			w.Header().Set("Link", fmt.Sprintf(`<https://example.invalid/repos?page=2&per_page=%s>; rel="next", <https://example.invalid/repos?page=4&per_page=%s>; rel="last"`, per, per))
		}
		_, _ = fmt.Fprintf(w, `[{"id":%s,"name":"repo-p%s","clone_url":"https://github.com/o/r%s.git","ssh_url":"git@github.com:o/r%s.git","archived":false,"fork":false,"topics":[],"default_branch":"main"}]`, page, page, page, page)
	})

	apiHandler := http.NewServeMux()
	apiHandler.Handle(baseURLPath+"/", http.StripPrefix(baseURLPath, mux))
	apiHandler.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		http.Error(w, "unexpected request "+req.URL.String(), http.StatusInternalServerError)
	})

	server := httptest.NewServer(apiHandler)
	defer server.Close()

	client := ghpkg.NewClient(nil)
	u, _ := url.Parse(server.URL + baseURLPath + "/")
	client.BaseURL = u
	client.UploadURL = u

	gh := Github{Client: client}

	_ = os.Setenv("GHORG_GITHUB_REPO_LIST_CONCURRENCY", "2")
	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	_ = os.Setenv("GHORG_GITHUB_TOKEN", "tok")
	defer func() {
		_ = os.Unsetenv("GHORG_GITHUB_REPO_LIST_CONCURRENCY")
		_ = os.Unsetenv("GHORG_CLONE_PROTOCOL")
		_ = os.Unsetenv("GHORG_GITHUB_TOKEN")
	}()

	resp, err := gh.GetOrgRepos("conctest")
	if err != nil {
		t.Fatal(err)
	}
	if len(resp) != 4 {
		t.Fatalf("want 4 repos, got %d", len(resp))
	}
	if maxInFlight > 2 {
		t.Fatalf("max concurrent list requests was %d, want at most 2", maxInFlight)
	}
	if maxInFlight < 2 {
		t.Fatalf("max concurrent list requests was %d, want 2 to confirm bounded parallelism", maxInFlight)
	}
}
