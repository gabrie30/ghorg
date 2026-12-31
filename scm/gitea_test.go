package scm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"code.gitea.io/sdk/gitea"
)

// TestGitea_PrivateRepoURLHasNoToken checks that only CloneURL carries the
// token. ghorg prints URL and sets it as the remote of each clone, so a token
// there would end up in logs and in .git/config.
func TestGitea_PrivateRepoURLHasNoToken(t *testing.T) {
	t.Setenv("GHORG_CLONE_PROTOCOL", "https")
	t.Setenv("GHORG_CLONE_WIKI", "true")
	t.Setenv("GHORG_TOPICS", "")
	t.Setenv("GHORG_SKIP_ARCHIVED", "false")
	t.Setenv("GHORG_SKIP_FORKS", "false")

	rp := mockGiteaRepository(1, "private-repo")
	rp.Private = true
	rp.HasWiki = true

	repos, err := Gitea{token: "secret-token"}.filter([]*gitea.Repository{rp})
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 {
		t.Fatalf("Expected the repo and its wiki, got %d entries", len(repos))
	}
	for _, r := range repos {
		if !strings.Contains(r.CloneURL, "secret-token@") {
			t.Errorf("Expected CloneURL to carry the token, got %q", r.CloneURL)
		}
		if strings.Contains(r.URL, "secret-token") {
			t.Errorf("Expected URL without the token, got %q", r.URL)
		}
	}
}

// TestGitea_WikiHasRepoName checks that a wiki carries its repo's name, so
// --match-prefix and the other name filters keep or drop the two together.
func TestGitea_WikiHasRepoName(t *testing.T) {
	t.Setenv("GHORG_CLONE_PROTOCOL", "https")
	t.Setenv("GHORG_CLONE_WIKI", "true")
	t.Setenv("GHORG_TOPICS", "")
	t.Setenv("GHORG_SKIP_ARCHIVED", "false")
	t.Setenv("GHORG_SKIP_FORKS", "false")

	rp := mockGiteaRepository(1, "api-core")
	rp.HasWiki = true

	repos, err := Gitea{}.filter([]*gitea.Repository{rp})
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 || !repos[1].IsWiki {
		t.Fatalf("Expected the repo and its wiki, got %+v", repos)
	}
	for _, r := range repos {
		if r.Name != "api-core" {
			t.Errorf("Expected Name=api-core for %q, got %q", r.Path, r.Name)
		}
	}
	if repos[1].Path != "api-core.wiki" {
		t.Errorf("Expected the wiki Path to stay api-core.wiki, got %q", repos[1].Path)
	}
}

// mockGiteaRepository creates a mock Gitea repository for testing
func mockGiteaRepository(id int64, name string) *gitea.Repository {
	return &gitea.Repository{
		ID:            id,
		Name:          name,
		FullName:      fmt.Sprintf("test-org/%s", name),
		CloneURL:      fmt.Sprintf("https://gitea.example.com/test-org/%s.git", name),
		SSHURL:        fmt.Sprintf("git@gitea.example.com:test-org/%s.git", name),
		Private:       false,
		Fork:          false,
		Archived:      false,
		DefaultBranch: "main",
		Owner: &gitea.User{
			UserName: "test-org",
		},
	}
}

// setupGiteaTest creates a test server and Gitea client for testing
func setupGiteaTest() (client Gitea, mux *http.ServeMux, serverURL string, teardown func()) {
	// Create a test HTTP server
	mux = http.NewServeMux()

	// Mock the version endpoint that Gitea client calls during initialization
	mux.HandleFunc("/api/v1/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "1.18.0"})
	})

	// Mock the settings endpoint
	mux.HandleFunc("/api/v1/settings/api", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"max_response_items": 50,
		})
	})

	server := httptest.NewServer(mux)

	// Create Gitea client with custom base URL
	giteaClient, err := gitea.NewClient(server.URL)
	if err != nil {
		panic(fmt.Sprintf("Failed to create Gitea client: %v", err))
	}

	client = Gitea{
		Client:  giteaClient,
		perPage: 10, // Small page size for testing pagination
	}

	return client, mux, server.URL, server.Close
}

func TestGitea_GetOrgRepos_SinglePage(t *testing.T) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	// Mock API response for single page
	repos := make([]*gitea.Repository, 5)
	for i := 0; i < 5; i++ {
		repos[i] = mockGiteaRepository(int64(i+1), fmt.Sprintf("repo-%03d", i+1))
	}

	mux.HandleFunc("/api/v1/orgs/test-org/repos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(repos)
	})

	// Set required environment variables
	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	defer func() { _ = os.Unsetenv("GHORG_CLONE_PROTOCOL") }()

	result, err := client.GetOrgRepos("test-org")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	if len(result) != 5 {
		t.Errorf("Expected 5 repositories, got %d", len(result))
	}

	// Verify repository data
	for i, repo := range result {
		expectedName := fmt.Sprintf("repo-%03d", i+1)
		if repo.Name != expectedName {
			t.Errorf("Expected repository name %s, got %s", expectedName, repo.Name)
		}
	}
}

func TestGitea_GetOrgRepos_SCMData(t *testing.T) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	repo := mockGiteaRepository(1, "repo1")
	repo.Size = 5
	repo.HasWiki = true

	mux.HandleFunc("/api/v1/orgs/test-org/repos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]*gitea.Repository{repo})
	})

	enableSCMData(t)
	t.Setenv("GHORG_CLONE_PROTOCOL", "https")
	t.Setenv("GHORG_CLONE_WIKI", "true")

	result, err := client.GetOrgRepos("test-org")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("Expected repo and wiki, got %d entries", len(result))
	}

	for _, r := range result {
		data := scmDataMap(t, r)
		if data["full_name"] != "test-org/repo1" || data["size"] != float64(5) {
			t.Errorf("Expected the Gitea repo object for %q, got %s", r.Path, r.SCMData)
		}
	}
}

func TestGitea_GetOrgRepos_MultiplePage_PaginationBugRegression(t *testing.T) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	// This test specifically catches the pagination bug where perPage was undefined
	// and defaulted to 0, causing infinite loops or early termination

	pageRequests := 0
	totalRepos := 25 // More than perPage (10) to force pagination

	mux.HandleFunc("/api/v1/orgs/test-org/repos", func(w http.ResponseWriter, r *http.Request) {
		pageRequests++

		// Parse page parameter
		page := 1
		if pageParam := r.URL.Query().Get("page"); pageParam != "" {
			if p, err := fmt.Sscanf(pageParam, "%d", &page); p != 1 || err != nil {
				page = 1
			}
		}

		// Calculate repositories for this page
		startIdx := (page - 1) * client.perPage
		endIdx := startIdx + client.perPage
		if endIdx > totalRepos {
			endIdx = totalRepos
		}

		// Handle pages beyond available data
		var repos []*gitea.Repository
		if startIdx < totalRepos {
			repos = make([]*gitea.Repository, 0, endIdx-startIdx)
			for i := startIdx; i < endIdx; i++ {
				repos = append(repos, mockGiteaRepository(int64(i+1), fmt.Sprintf("repo-%03d", i+1)))
			}
		} else {
			repos = []*gitea.Repository{}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(repos)
	})

	// Set required environment variables
	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	defer func() { _ = os.Unsetenv("GHORG_CLONE_PROTOCOL") }()

	result, err := client.GetOrgRepos("test-org")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	// Verify all repositories were fetched across multiple pages
	if len(result) != totalRepos {
		t.Errorf("Expected %d repositories, got %d", totalRepos, len(result))
	}

	// Verify pagination occurred with parallel fetching
	// With parallel pagination, we fetch in batches of 10 pages at a time
	// So for 25 repos (3 pages), we'll request: page 1 + pages 2-11 (batch) = 11 requests total
	// This is expected - we make more requests but get better performance through concurrency
	expectedMinPages := 3  // At minimum we need 3 pages for 25 repos (10+10+5)
	expectedMaxPages := 11 // With batch size of 10, we'll request up to page 11
	if pageRequests < expectedMinPages || pageRequests > expectedMaxPages {
		t.Errorf("Expected between %d and %d page requests (parallel pagination), got %d",
			expectedMinPages, expectedMaxPages, pageRequests)
	}

	// Verify repository data continuity across pages
	for i, repo := range result {
		expectedName := fmt.Sprintf("repo-%03d", i+1)
		if repo.Name != expectedName {
			t.Errorf("Expected repository name %s, got %s", expectedName, repo.Name)
		}
	}
}

func TestGitea_GetOrgRepos_ExactPageBoundary(t *testing.T) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	// Test the exact scenario that caused the original bug:
	// When repositories count is exactly divisible by perPage
	totalRepos := 50 // Exactly 5 pages of 10 repos each

	mux.HandleFunc("/api/v1/orgs/test-org/repos", func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if pageParam := r.URL.Query().Get("page"); pageParam != "" {
			_, _ = fmt.Sscanf(pageParam, "%d", &page)
		}

		startIdx := (page - 1) * client.perPage
		endIdx := startIdx + client.perPage
		if endIdx > totalRepos {
			endIdx = totalRepos
		}

		// Handle pages beyond available data
		var repos []*gitea.Repository
		if startIdx < totalRepos {
			repos = make([]*gitea.Repository, 0, endIdx-startIdx)
			for i := startIdx; i < endIdx; i++ {
				repos = append(repos, mockGiteaRepository(int64(i+1), fmt.Sprintf("repo-%03d", i+1)))
			}
		} else {
			repos = []*gitea.Repository{}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(repos)
	})

	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	defer func() { _ = os.Unsetenv("GHORG_CLONE_PROTOCOL") }()

	result, err := client.GetOrgRepos("test-org")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	// This would fail with the original bug where perPage was undefined (defaulting to 0)
	// The comparison len(rps) < perPage would be len(rps) < 0, always false, causing infinite loop
	if len(result) != totalRepos {
		t.Errorf("Expected %d repositories, got %d - this indicates a pagination bug", totalRepos, len(result))
	}
}

func TestGitea_GetUserRepos_PaginationBugRegression(t *testing.T) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	// Test user repository pagination - same bug affects GetUserRepos
	totalRepos := 15

	mux.HandleFunc("/api/v1/users/test-user/repos", func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if pageParam := r.URL.Query().Get("page"); pageParam != "" {
			_, _ = fmt.Sscanf(pageParam, "%d", &page)
		}

		startIdx := (page - 1) * client.perPage
		endIdx := startIdx + client.perPage
		if endIdx > totalRepos {
			endIdx = totalRepos
		}

		// Handle pages beyond available data
		var repos []*gitea.Repository
		if startIdx < totalRepos {
			repos = make([]*gitea.Repository, 0, endIdx-startIdx)
			for i := startIdx; i < endIdx; i++ {
				repos = append(repos, mockGiteaRepository(int64(i+1), fmt.Sprintf("user-repo-%03d", i+1)))
			}
		} else {
			repos = []*gitea.Repository{}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(repos)
	})

	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	defer func() { _ = os.Unsetenv("GHORG_CLONE_PROTOCOL") }()

	result, err := client.GetUserRepos("test-user")
	if err != nil {
		t.Fatalf("GetUserRepos failed: %v", err)
	}

	if len(result) != totalRepos {
		t.Errorf("Expected %d repositories, got %d", totalRepos, len(result))
	}
}

func TestGitea_GetOrgRepos_EmptyResponse(t *testing.T) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	mux.HandleFunc("/api/v1/orgs/empty-org/repos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]*gitea.Repository{})
	})

	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	defer func() { _ = os.Unsetenv("GHORG_CLONE_PROTOCOL") }()

	result, err := client.GetOrgRepos("empty-org")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	if len(result) != 0 {
		t.Errorf("Expected 0 repositories for empty org, got %d", len(result))
	}
}

func TestGitea_GetOrgRepos_NotFound(t *testing.T) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	mux.HandleFunc("/api/v1/orgs/nonexistent-org/repos", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("404 Not Found"))
	})

	_, err := client.GetOrgRepos("nonexistent-org")
	if err == nil {
		t.Fatal("Expected error for nonexistent org, got nil")
	}

	expectedError := `org "nonexistent-org" not found`
	if err.Error() != expectedError {
		t.Errorf("Expected error '%s', got '%s'", expectedError, err.Error())
	}
}

// Benchmark test to ensure pagination doesn't cause performance issues
func BenchmarkGitea_GetOrgRepos_LargePagination(b *testing.B) {
	client, mux, _, teardown := setupGiteaTest()
	defer teardown()

	totalRepos := 500 // Large number of repositories

	mux.HandleFunc("/api/v1/orgs/large-org/repos", func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if pageParam := r.URL.Query().Get("page"); pageParam != "" {
			_, _ = fmt.Sscanf(pageParam, "%d", &page)
		}

		startIdx := (page - 1) * client.perPage
		endIdx := startIdx + client.perPage
		if endIdx > totalRepos {
			endIdx = totalRepos
		}

		repos := make([]*gitea.Repository, 0, endIdx-startIdx)
		for i := startIdx; i < endIdx; i++ {
			repos = append(repos, mockGiteaRepository(int64(i+1), fmt.Sprintf("bench-repo-%03d", i+1)))
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(repos)
	})

	_ = os.Setenv("GHORG_CLONE_PROTOCOL", "https")
	defer func() { _ = os.Unsetenv("GHORG_CLONE_PROTOCOL") }()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := client.GetOrgRepos("large-org")
		if err != nil {
			b.Fatalf("GetOrgRepos failed: %v", err)
		}
		if len(result) != totalRepos {
			b.Errorf("Expected %d repositories, got %d", totalRepos, len(result))
		}
	}
}
