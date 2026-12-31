package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gabrie30/ghorg/scm"
)

func TestValidateFilterRegexes(t *testing.T) {
	testCases := []struct {
		name      string
		scmType   string
		envVar    string
		regex     string
		wantError bool
	}{
		{name: "valid match regex", scmType: "github", envVar: "GHORG_MATCH_REGEX", regex: "^app-"},
		{name: "invalid match regex", scmType: "github", envVar: "GHORG_MATCH_REGEX", regex: "(", wantError: true},
		{name: "invalid exclude regex", scmType: "github", envVar: "GHORG_EXCLUDE_MATCH_REGEX", regex: "[", wantError: true},
		{name: "valid gitlab group regex", scmType: "gitlab", envVar: "GHORG_GITLAB_GROUP_MATCH_REGEX", regex: "^team-a/"},
		{name: "invalid gitlab group match regex", scmType: "gitlab", envVar: "GHORG_GITLAB_GROUP_MATCH_REGEX", regex: "(", wantError: true},
		{name: "invalid gitlab group exclude regex", scmType: "gitlab", envVar: "GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", regex: "a)", wantError: true},
		// GitLab only settings left in a shared config must not break other SCMs
		{name: "gitlab group regex ignored for other scms", scmType: "github", envVar: "GHORG_GITLAB_GROUP_MATCH_REGEX", regex: "("},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			for _, envVar := range []string{"GHORG_MATCH_REGEX", "GHORG_EXCLUDE_MATCH_REGEX", "GHORG_GITLAB_GROUP_MATCH_REGEX", "GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX"} {
				t.Setenv(envVar, "")
			}
			t.Setenv("GHORG_SCM_TYPE", tc.scmType)
			t.Setenv(tc.envVar, tc.regex)

			err := validateFilterRegexes()
			if tc.wantError && (err == nil || !strings.Contains(err.Error(), tc.envVar)) {
				t.Errorf("Expected an error naming %s, got %v", tc.envVar, err)
			}
			if !tc.wantError && err != nil {
				t.Errorf("Expected no error, got %v", err)
			}
		})
	}
}

func TestRepositoryFilter_FilterByRegexMatch(t *testing.T) {
	filter := NewRepositoryFilter()

	testCases := []struct {
		name          string
		regex         string
		repos         []scm.Repo
		expectedRepos []scm.Repo
	}{
		{
			name:  "matches repos with prefix",
			regex: "^test-",
			repos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "test-repo2"},
				{Name: "other-repo"},
			},
			expectedRepos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "test-repo2"},
			},
		},
		{
			name:  "matches repos with suffix",
			regex: "-lib$",
			repos: []scm.Repo{
				{Name: "utils-lib"},
				{Name: "core-lib"},
				{Name: "main-app"},
			},
			expectedRepos: []scm.Repo{
				{Name: "utils-lib"},
				{Name: "core-lib"},
			},
		},
		{
			name:          "includes zero-width matches",
			regex:         `\b$`,
			repos:         []scm.Repo{{Name: "repo-one"}, {Name: "repo-two-"}},
			expectedRepos: []scm.Repo{{Name: "repo-one"}},
		},
		{
			name:          "no matches",
			regex:         "^nonexistent",
			repos:         []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
			expectedRepos: []scm.Repo{},
		},
		{
			name:          "empty regex returns all",
			regex:         "",
			repos:         []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
			expectedRepos: []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Setenv("GHORG_MATCH_REGEX", tc.regex)
			defer func() { _ = os.Unsetenv("GHORG_MATCH_REGEX") }()

			result := filter.FilterByRegexMatch(tc.repos)
			if !reflect.DeepEqual(result, tc.expectedRepos) {
				t.Errorf("Expected %v, got %v", tc.expectedRepos, result)
			}
		})
	}
}

func TestRepositoryFilter_FilterByExcludeRegexMatch(t *testing.T) {
	filter := NewRepositoryFilter()

	testCases := []struct {
		name          string
		regex         string
		repos         []scm.Repo
		expectedRepos []scm.Repo
	}{
		{
			name:  "excludes repos with prefix",
			regex: "^test-",
			repos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "test-repo2"},
				{Name: "other-repo"},
			},
			expectedRepos: []scm.Repo{
				{Name: "other-repo"},
			},
		},
		{
			name:  "excludes repos with suffix",
			regex: "-test$",
			repos: []scm.Repo{
				{Name: "utils-test"},
				{Name: "core-lib"},
				{Name: "main-test"},
			},
			expectedRepos: []scm.Repo{
				{Name: "core-lib"},
			},
		},
		{
			name:          "excludes zero-width matches",
			regex:         `\b$`,
			repos:         []scm.Repo{{Name: "repo-one"}, {Name: "repo-two-"}},
			expectedRepos: []scm.Repo{{Name: "repo-two-"}},
		},
		{
			name:          "no exclusions",
			regex:         "^nonexistent",
			repos:         []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
			expectedRepos: []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Setenv("GHORG_EXCLUDE_MATCH_REGEX", tc.regex)
			defer func() { _ = os.Unsetenv("GHORG_EXCLUDE_MATCH_REGEX") }()

			result := filter.FilterByExcludeRegexMatch(tc.repos)
			if !reflect.DeepEqual(result, tc.expectedRepos) {
				t.Errorf("Expected %v, got %v", tc.expectedRepos, result)
			}
		})
	}
}

func TestRepositoryFilter_FilterByMatchPrefix(t *testing.T) {
	filter := NewRepositoryFilter()

	testCases := []struct {
		name          string
		prefix        string
		repos         []scm.Repo
		expectedRepos []scm.Repo
	}{
		{
			name:   "matches single prefix",
			prefix: "test",
			repos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "Test-Repo2"}, // Should match case-insensitive
				{Name: "other-repo"},
			},
			expectedRepos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "Test-Repo2"},
			},
		},
		{
			name:   "matches multiple prefixes",
			prefix: "test,lib",
			repos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "lib-utils"},
				{Name: "other-repo"},
				{Name: "lib-core"},
			},
			expectedRepos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "lib-utils"},
				{Name: "lib-core"},
			},
		},
		{
			name:          "no matches",
			prefix:        "nonexistent",
			repos:         []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
			expectedRepos: []scm.Repo{},
		},
		{
			name:          "ignores spaces and a trailing comma",
			prefix:        "test, lib,",
			repos:         []scm.Repo{{Name: "test-repo1"}, {Name: "lib-utils"}, {Name: "other-repo"}},
			expectedRepos: []scm.Repo{{Name: "test-repo1"}, {Name: "lib-utils"}},
		},
		{
			name:          "only commas and spaces",
			prefix:        " , ",
			repos:         []scm.Repo{{Name: "test-repo1"}, {Name: "other-repo"}},
			expectedRepos: []scm.Repo{{Name: "test-repo1"}, {Name: "other-repo"}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Setenv("GHORG_MATCH_PREFIX", tc.prefix)
			defer func() { _ = os.Unsetenv("GHORG_MATCH_PREFIX") }()

			result := filter.FilterByMatchPrefix(tc.repos)
			if !reflect.DeepEqual(result, tc.expectedRepos) {
				t.Errorf("Expected %v, got %v", tc.expectedRepos, result)
			}
		})
	}
}

func TestRepositoryFilter_FilterByExcludeMatchPrefix(t *testing.T) {
	filter := NewRepositoryFilter()

	testCases := []struct {
		name          string
		prefix        string
		repos         []scm.Repo
		expectedRepos []scm.Repo
	}{
		{
			name:   "excludes single prefix",
			prefix: "test",
			repos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "Test-Repo2"}, // Should exclude case-insensitive
				{Name: "other-repo"},
			},
			expectedRepos: []scm.Repo{
				{Name: "other-repo"},
			},
		},
		{
			name:   "excludes multiple prefixes",
			prefix: "test,lib",
			repos: []scm.Repo{
				{Name: "test-repo1"},
				{Name: "lib-utils"},
				{Name: "other-repo"},
				{Name: "main-app"},
			},
			expectedRepos: []scm.Repo{
				{Name: "other-repo"},
				{Name: "main-app"},
			},
		},
		{
			name:          "no exclusions",
			prefix:        "nonexistent",
			repos:         []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
			expectedRepos: []scm.Repo{{Name: "repo1"}, {Name: "repo2"}},
		},
		{
			name:          "ignores spaces and a trailing comma",
			prefix:        "test, lib,",
			repos:         []scm.Repo{{Name: "test-repo1"}, {Name: "lib-utils"}, {Name: "other-repo"}},
			expectedRepos: []scm.Repo{{Name: "other-repo"}},
		},
		{
			name:          "only commas and spaces",
			prefix:        " , ",
			repos:         []scm.Repo{{Name: "test-repo1"}, {Name: "other-repo"}},
			expectedRepos: []scm.Repo{{Name: "test-repo1"}, {Name: "other-repo"}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Setenv("GHORG_EXCLUDE_MATCH_PREFIX", tc.prefix)
			defer func() { _ = os.Unsetenv("GHORG_EXCLUDE_MATCH_PREFIX") }()

			result := filter.FilterByExcludeMatchPrefix(tc.repos)
			if !reflect.DeepEqual(result, tc.expectedRepos) {
				t.Errorf("Expected %v, got %v", tc.expectedRepos, result)
			}
		})
	}
}

func TestRepositoryFilter_GitHubWikis(t *testing.T) {
	t.Cleanup(UnsetEnv("GHORG_"))
	// Keep a ghorgonly or ghorgignore in the developer's config dir out of the filters. Setting HOME
	// is not enough, the home dir is cached after the first lookup in the test binary.
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv("GHORG_ONLY_PATH", missing)
	t.Setenv("GHORG_IGNORE_PATH", missing)
	t.Setenv("GHORG_CLONE_WIKI", "true")
	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/user", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"login":"test"}`)
	})
	mux.HandleFunc("/api/v3/orgs/demo/repos", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"name":"api-core","has_wiki":true,"ssh_url":"git@example.com:demo/api-core.git"},
			{"name":"web-ui","has_wiki":true,"ssh_url":"git@example.com:demo/web-ui.git"}
		]`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	t.Setenv("GHORG_SCM_BASE_URL", server.URL)

	client, err := scm.GetClient("github")
	if err != nil {
		t.Fatal(err)
	}
	repos, err := client.GetOrgRepos("demo")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ env, value, want string }{
		{"GHORG_MATCH_PREFIX", "api-", "api-core"},
		{"GHORG_EXCLUDE_MATCH_PREFIX", "api-", "web-ui"},
		{"GHORG_MATCH_REGEX", "^api-core$", "api-core"},
		{"GHORG_EXCLUDE_MATCH_REGEX", "^api-core$", "web-ui"},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			var got []string
			for _, repo := range NewRepositoryFilter().ApplyAllFilters(repos) {
				got = append(got, repo.Path)
			}
			want := []string{tc.want, tc.want + ".wiki"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestRepositoryFilter_FilterByGhorgignore(t *testing.T) {
	filter := NewRepositoryFilter()

	testCases := []struct {
		name          string
		ignoreContent string
		repos         []scm.Repo
		expectedRepos []scm.Repo
	}{
		{
			name:          "filters out matching URLs",
			ignoreContent: "shouldbeignored",
			repos: []scm.Repo{
				{Name: "repo1", URL: "https://github.com/org/repo1"},
				{Name: "shouldbeignored", URL: "https://github.com/org/shouldbeignored"},
			},
			expectedRepos: []scm.Repo{
				{Name: "repo1", URL: "https://github.com/org/repo1"},
			},
		},
		{
			name:          "filters multiple patterns",
			ignoreContent: "test-repo\nold-project",
			repos: []scm.Repo{
				{Name: "repo1", URL: "https://github.com/org/repo1"},
				{Name: "test-repo", URL: "https://github.com/org/test-repo"},
				{Name: "old-project", URL: "https://github.com/org/old-project"},
			},
			expectedRepos: []scm.Repo{
				{Name: "repo1", URL: "https://github.com/org/repo1"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Create temporary ignore file
			tmpfile, err := createTempFileWithContent(tc.ignoreContent)
			if err != nil {
				t.Fatalf("Failed to create temp file: %v", err)
			}
			defer func() { _ = os.Remove(tmpfile.Name()) }()

			_ = os.Setenv("GHORG_IGNORE_PATH", tmpfile.Name())
			defer func() { _ = os.Unsetenv("GHORG_IGNORE_PATH") }()

			result := filter.FilterByGhorgignore(tc.repos)
			if !reflect.DeepEqual(result, tc.expectedRepos) {
				t.Errorf("Expected %v, got %v", tc.expectedRepos, result)
			}
		})
	}
}

func TestRepositoryFilter_FilterByGhorgonly(t *testing.T) {
	filter := NewRepositoryFilter()

	testCases := []struct {
		name          string
		onlyContent   string
		repos         []scm.Repo
		expectedRepos []scm.Repo
	}{
		{
			name:        "includes only matching URLs",
			onlyContent: "important",
			repos: []scm.Repo{
				{Name: "repo1", URL: "https://github.com/org/repo1"},
				{Name: "important-repo", URL: "https://github.com/org/important-repo"},
				{Name: "another-repo", URL: "https://github.com/org/another-repo"},
			},
			expectedRepos: []scm.Repo{
				{Name: "important-repo", URL: "https://github.com/org/important-repo"},
			},
		},
		{
			name:        "ignores spaces around patterns and blank lines",
			onlyContent: "api-gateway \n  \n\tuser-service\n",
			repos: []scm.Repo{
				{Name: "api-gateway", URL: "https://github.com/org/api-gateway"},
				{Name: "user-service", URL: "https://github.com/org/user-service"},
				{Name: "frontend", URL: "https://github.com/org/frontend"},
			},
			expectedRepos: []scm.Repo{
				{Name: "api-gateway", URL: "https://github.com/org/api-gateway"},
				{Name: "user-service", URL: "https://github.com/org/user-service"},
			},
		},
		{
			name:        "includes multiple patterns",
			onlyContent: "api\nservice",
			repos: []scm.Repo{
				{Name: "repo1", URL: "https://github.com/org/repo1"},
				{Name: "api-gateway", URL: "https://github.com/org/api-gateway"},
				{Name: "user-service", URL: "https://github.com/org/user-service"},
				{Name: "frontend", URL: "https://github.com/org/frontend"},
			},
			expectedRepos: []scm.Repo{
				{Name: "api-gateway", URL: "https://github.com/org/api-gateway"},
				{Name: "user-service", URL: "https://github.com/org/user-service"},
			},
		},
		{
			name:        "no matches returns empty",
			onlyContent: "nonexistent",
			repos: []scm.Repo{
				{Name: "repo1", URL: "https://github.com/org/repo1"},
				{Name: "repo2", URL: "https://github.com/org/repo2"},
			},
			expectedRepos: []scm.Repo{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Create temporary only file
			tmpfile, err := createTempFileWithContent(tc.onlyContent)
			if err != nil {
				t.Fatalf("Failed to create temp file: %v", err)
			}
			defer func() { _ = os.Remove(tmpfile.Name()) }()

			_ = os.Setenv("GHORG_ONLY_PATH", tmpfile.Name())
			defer func() { _ = os.Unsetenv("GHORG_ONLY_PATH") }()

			result := filter.FilterByGhorgonly(tc.repos)
			if !reflect.DeepEqual(result, tc.expectedRepos) {
				t.Errorf("Expected %v, got %v", tc.expectedRepos, result)
			}
		})
	}
}

func TestRepositoryFilter_FilterByTargetReposPath(t *testing.T) {
	filter := NewRepositoryFilter()

	testCases := []struct {
		name          string
		targetContent string
		repos         []scm.Repo
		expectedRepos []scm.Repo
	}{
		{
			name:          "filters to target repos only",
			targetContent: "target-repo\nother-target",
			repos: []scm.Repo{
				{Name: "target-repo", URL: "https://github.com/org/target-repo.git"},
				{Name: "other-target", URL: "https://github.com/org/other-target.git"},
				{Name: "unwanted", URL: "https://github.com/org/unwanted.git"},
			},
			expectedRepos: []scm.Repo{
				{Name: "target-repo", URL: "https://github.com/org/target-repo.git"},
				{Name: "other-target", URL: "https://github.com/org/other-target.git"},
			},
		},
		{
			name:          "handles case insensitive matching",
			targetContent: "Target-Repo",
			repos: []scm.Repo{
				{Name: "target-repo", URL: "https://github.com/org/target-repo.git"},
				{Name: "other", URL: "https://github.com/org/other.git"},
			},
			expectedRepos: []scm.Repo{
				{Name: "target-repo", URL: "https://github.com/org/target-repo.git"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Create temporary target file
			tmpfile, err := createTempFileWithContent(tc.targetContent)
			if err != nil {
				t.Fatalf("Failed to create temp file: %v", err)
			}
			defer func() { _ = os.Remove(tmpfile.Name()) }()

			_ = os.Setenv("GHORG_TARGET_REPOS_PATH", tmpfile.Name())
			defer func() { _ = os.Unsetenv("GHORG_TARGET_REPOS_PATH") }()

			result := filter.FilterByTargetReposPath(tc.repos)
			if !reflect.DeepEqual(result, tc.expectedRepos) {
				t.Errorf("Expected %v, got %v", tc.expectedRepos, result)
			}
		})
	}
}

func TestRepositoryFilter_ApplyAllFilters(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	filter := NewRepositoryFilter()
	repos := []scm.Repo{
		{Name: "test-repo1", URL: "https://github.com/org/test-repo1.git"},
		{Name: "test-repo2", URL: "https://github.com/org/test-repo2.git"},
		{Name: "lib-utils", URL: "https://github.com/org/lib-utils.git"},
		{Name: "ignored", URL: "https://github.com/org/ignored.git"},
		{Name: "other", URL: "https://github.com/org/other.git"},
	}

	// Set up regex filter to match test- prefix
	_ = os.Setenv("GHORG_MATCH_REGEX", "^test-")

	// Set up ghorgignore
	tmpfile, err := createTempFileWithContent("ignored")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpfile.Name()) }()
	_ = os.Setenv("GHORG_IGNORE_PATH", tmpfile.Name())

	// Ensure no ghorgonly file is used by pointing to non-existent file
	_ = os.Setenv("GHORG_ONLY_PATH", "/tmp/nonexistent-ghorgonly-file-for-test")

	result := filter.ApplyAllFilters(repos)

	expected := []scm.Repo{
		{Name: "test-repo1", URL: "https://github.com/org/test-repo1.git"},
		{Name: "test-repo2", URL: "https://github.com/org/test-repo2.git"},
	}

	if !reflect.DeepEqual(result, expected) {
		t.Errorf("Expected %v, got %v", expected, result)
	}
}

// Benchmark tests for performance validation
func BenchmarkRepositoryFilter_FilterByRegexMatch(b *testing.B) {
	filter := NewRepositoryFilter()
	_ = os.Setenv("GHORG_MATCH_REGEX", "^test-")
	defer func() { _ = os.Unsetenv("GHORG_MATCH_REGEX") }()

	// Create 1000 test repos
	repos := make([]scm.Repo, 1000)
	for i := 0; i < 1000; i++ {
		if i%2 == 0 {
			repos[i] = scm.Repo{Name: "test-repo" + string(rune(i))}
		} else {
			repos[i] = scm.Repo{Name: "other-repo" + string(rune(i))}
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		filter.FilterByRegexMatch(repos)
	}
}

func BenchmarkRepositoryFilter_FilterByPrefix(b *testing.B) {
	filter := NewRepositoryFilter()
	_ = os.Setenv("GHORG_MATCH_PREFIX", "test,lib,core")
	defer func() { _ = os.Unsetenv("GHORG_MATCH_PREFIX") }()

	// Create 1000 test repos
	repos := make([]scm.Repo, 1000)
	prefixes := []string{"test", "lib", "core", "other", "main"}
	for i := 0; i < 1000; i++ {
		repos[i] = scm.Repo{Name: prefixes[i%5] + "-repo" + string(rune(i))}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		filter.FilterByMatchPrefix(repos)
	}
}

func TestRepositoryFilter_FilterFilesInXDGConfigHome(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("GHORG_IGNORE_PATH", "")
	t.Setenv("GHORG_ONLY_PATH", "")

	confDir := filepath.Join(xdg, "ghorg")
	if err := os.MkdirAll(confDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"ghorgignore": "ignored", "ghorgonly": "org/"} {
		if err := os.WriteFile(filepath.Join(confDir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	repos := []scm.Repo{
		{Name: "repo1", URL: "https://github.com/org/repo1"},
		{Name: "ignored", URL: "https://github.com/org/ignored"},
		{Name: "repo2", URL: "https://github.com/other/repo2"},
	}
	filter := NewRepositoryFilter()

	result := filter.FilterByGhorgignore(repos)
	if expected := []scm.Repo{repos[0], repos[2]}; !reflect.DeepEqual(result, expected) {
		t.Errorf("ghorgignore: expected %v, got %v", expected, result)
	}

	result = filter.FilterByGhorgonly(repos)
	if expected := []scm.Repo{repos[0], repos[1]}; !reflect.DeepEqual(result, expected) {
		t.Errorf("ghorgonly: expected %v, got %v", expected, result)
	}
}
