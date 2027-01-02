package cmd

import (
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gabrie30/ghorg/git"
	"github.com/gabrie30/ghorg/scm"
)

// ExtendedMockGitClient extends the existing MockGitClient with additional methods needed for RepositoryProcessor
type ExtendedMockGitClient struct {
	MockGitClient
	shouldFailClone             bool
	failCloneNames              map[string]bool
	shouldFailCheckout          bool
	shouldFailSetOrigin         bool
	shouldFailPull              bool
	shouldFailLfsFetch          bool
	shouldReturnEmptyRepo       bool
	shouldReturnDirtyStatus     bool
	shouldFailShortStatus       bool
	shouldReturnUnpushedCommits bool
	unpushedRef                 string
	preCommitCount              int
	postCommitCount             int
	currentBranch               string
	checkoutBranchCalled        bool
	checkoutBranchArg           string
	setOriginCalls              int
	cleanCalled                 bool
	resetCalled                 bool
}

func NewExtendedMockGit() *ExtendedMockGitClient {
	return &ExtendedMockGitClient{
		MockGitClient:   NewMockGit(),
		preCommitCount:  5,
		postCommitCount: 7,
		currentBranch:   "main",
	}
}

func (g *ExtendedMockGitClient) Clone(repo scm.Repo) error {
	if g.shouldFailClone || g.failCloneNames[repo.Name] {
		return errors.New("mock clone error")
	}
	return g.MockGitClient.Clone(repo)
}

func (g *ExtendedMockGitClient) Checkout(repo scm.Repo) error {
	if g.shouldFailCheckout {
		return errors.New("mock checkout error")
	}
	if g.shouldReturnEmptyRepo {
		return errors.New("Cannot checkout any specific branch in an empty repository")
	}
	return g.MockGitClient.Checkout(repo)
}

func (g *ExtendedMockGitClient) SetOrigin(repo scm.Repo) error {
	g.setOriginCalls++
	if g.shouldFailSetOrigin {
		return errors.New("mock set origin error")
	}
	return g.MockGitClient.SetOrigin(repo)
}

func (g *ExtendedMockGitClient) RepoCommitCount(repo scm.Repo) (int, error) {
	// First call returns pre-pull count, second call returns post-pull count
	if repo.Commits.CountPrePull == 0 {
		return g.preCommitCount, nil
	}
	return g.postCommitCount, nil
}

func (g *ExtendedMockGitClient) ShortStatus(repo scm.Repo) (string, error) {
	if g.shouldFailShortStatus {
		return "", errors.New("mock status error")
	}
	if g.shouldReturnDirtyStatus {
		return " M modified_file.go", nil
	}
	return "", nil
}

func (g *ExtendedMockGitClient) RevListCompare(repo scm.Repo, ref1 string, ref2 string) (string, error) {
	if g.shouldReturnUnpushedCommits || ref1 == g.unpushedRef {
		return "abc123\ndef456", nil
	}
	return "", nil
}

func (g *ExtendedMockGitClient) GetCurrentBranch(repo scm.Repo) (string, error) {
	return g.currentBranch, nil
}

func (g *ExtendedMockGitClient) CheckoutBranch(repo scm.Repo, branch string) error {
	g.checkoutBranchCalled = true
	g.checkoutBranchArg = branch
	return nil
}

func (g *ExtendedMockGitClient) Pull(repo scm.Repo) error {
	if g.shouldFailPull {
		return errors.New("mock pull error")
	}
	return g.MockGitClient.Pull(repo)
}

func (g *ExtendedMockGitClient) LfsFetchAll(repo scm.Repo) error {
	if g.shouldFailLfsFetch {
		return errors.New("mock lfs fetch error")
	}
	return g.MockGitClient.LfsFetchAll(repo)
}

func (g *ExtendedMockGitClient) Clean(repo scm.Repo) error {
	g.cleanCalled = true
	return g.MockGitClient.Clean(repo)
}

func (g *ExtendedMockGitClient) Reset(repo scm.Repo) error {
	g.resetCalled = true
	return g.MockGitClient.Reset(repo)
}

func TestRepositoryProcessor_ExistingGist(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	for _, tc := range []struct {
		name, branch, want string
	}{
		{"default branch", "", "main"},
		{"explicit branch", "master", "master"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GHORG_BRANCH", tc.branch)
			f := newPullFixture(t)
			f.pushUpstream(tc.want, "update.txt")
			repo := scm.Repo{
				HostPath: f.work, URL: f.origin, CloneURL: f.origin,
				IsGitHubGist: true, CloneBranch: "master",
			}
			processor := NewRepositoryProcessor(git.NewGit())
			if !processor.handleExistingRepository(&repo, &RepoResult{}) {
				t.Fatalf("gist update failed: %v", processor.stats.CloneErrors)
			}
			if got := mustGit(t, f.work, "branch", "--show-current"); got != tc.want {
				t.Fatalf("got branch %q, want %q", got, tc.want)
			}
			if got := readTestFile(t, filepath.Join(f.work, "update.txt")); got != "update.txt\n" {
				t.Fatalf("unexpected gist contents: %q", got)
			}
		})
	}
}

func TestRepositoryProcessor_ProtectLocal_GistDefaultBranch(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	t.Setenv("GHORG_PROTECT_LOCAL", "true")
	mockGit := NewExtendedMockGit()
	mockGit.currentBranch = "feature"
	mockGit.unpushedRef = "refs/heads/main"
	processor := NewRepositoryProcessor(mockGit)
	repo := scm.Repo{IsGitHubGist: true, CloneBranch: "master"}
	if processor.handleExistingRepository(&repo, &RepoResult{}) || processor.stats.ProtectedCount != 1 {
		t.Fatal("expected local commits on the gist default branch to prevent the pull")
	}
}

func TestRepositoryProcessor_NewRepositoryProcessor(t *testing.T) {
	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	if processor == nil {
		t.Fatal("Expected processor to be created")
	}

	if processor.git != mockGit {
		t.Error("Expected git client to be set correctly")
	}

	if processor.stats == nil {
		t.Error("Expected stats to be initialized")
	}

	if processor.mutex == nil {
		t.Error("Expected mutex to be initialized")
	}
}

func TestRepositoryProcessor_ProcessRepository_NewRepository(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	// Set up temporary directory
	dir, err := os.MkdirTemp("", "ghorg_test_process_new_repo")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	if stats.CloneCount != 1 {
		t.Errorf("Expected clone count to be 1, got %d", stats.CloneCount)
	}

	if stats.PulledCount != 0 {
		t.Errorf("Expected pulled count to be 0, got %d", stats.PulledCount)
	}

	if len(stats.CloneErrors) != 0 {
		t.Errorf("Expected no clone errors, got %v", stats.CloneErrors)
	}
}

func TestRepositoryProcessor_ProcessRepository_ExistingRepository(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_process_existing_repo")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	if stats.CloneCount != 0 {
		t.Errorf("Expected clone count to be 0, got %d", stats.CloneCount)
	}

	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}

	// Check that commit diff was calculated
	if stats.NewCommits != (mockGit.postCommitCount - mockGit.preCommitCount) {
		t.Errorf("Expected new commits to be %d, got %d",
			mockGit.postCommitCount-mockGit.preCommitCount, stats.NewCommits)
	}

	// Verify that CountDiff was properly calculated on the repo
	if repo.Commits.CountDiff != (mockGit.postCommitCount - mockGit.preCommitCount) {
		t.Errorf("Expected repo CountDiff to be %d, got %d",
			mockGit.postCommitCount-mockGit.preCommitCount, repo.Commits.CountDiff)
	}
}

func TestRepositoryProcessor_ProcessRepository_CloneError(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir, err := os.MkdirTemp("", "ghorg_test_process_clone_error")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	mockGit.shouldFailClone = true
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	if stats.CloneCount != 0 {
		t.Errorf("Expected clone count to be 0, got %d", stats.CloneCount)
	}

	if len(stats.CloneErrors) != 1 {
		t.Errorf("Expected 1 clone error, got %d", len(stats.CloneErrors))
	}

	if stats.CloneErrors[0] == "" {
		t.Error("Expected error message to be set")
	}
}

// A repo without the --branch branch is cloned and kept, so its origin must not keep the token
func TestRepositoryProcessor_ProcessRepository_MissingBranchStripsCredentials(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	t.Setenv("GHORG_BRANCH", "missing")

	dir := t.TempDir()
	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	mockGit.shouldFailCheckout = true
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneURL:    "https://token@github.com/org/test-repo",
		CloneBranch: "missing",
	}
	processor.ProcessRepository(&repo, make(map[string]bool), false, "test-repo", 0)

	if mockGit.setOriginCalls != 1 {
		t.Errorf("Expected origin to be set without credentials once, got %d calls", mockGit.setOriginCalls)
	}

	stats := processor.GetStats()
	if stats.CloneCount != 0 {
		t.Errorf("Expected clone count to be 0, got %d", stats.CloneCount)
	}
	if len(stats.CloneInfos) != 1 {
		t.Errorf("Expected 1 clone info, got %d", len(stats.CloneInfos))
	}
	if len(stats.CloneErrors) != 0 {
		t.Errorf("Expected no clone errors, got %v", stats.CloneErrors)
	}
}

func TestRepositoryProcessor_ProcessRepository_WikiHandling(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir, err := os.MkdirTemp("", "ghorg_test_process_wiki")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	mockGit.shouldFailClone = true // Simulate wiki with no content
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo.wiki",
		CloneBranch: "main",
		IsWiki:      true,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo.wiki", 0)

	stats := processor.GetStats()
	if len(stats.CloneInfos) != 1 {
		t.Errorf("Expected 1 clone info message, got %d", len(stats.CloneInfos))
	}

	if len(stats.CloneErrors) != 0 {
		t.Errorf("Expected no clone errors for wiki, got %d", len(stats.CloneErrors))
	}
}

func TestRepositoryProcessor_ProcessRepository_BackupMode(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_BACKUP", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_backup_mode")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	if stats.UpdateRemoteCount != 1 {
		t.Errorf("Expected update remote count to be 1, got %d", stats.UpdateRemoteCount)
	}
}

func TestRepositoryProcessor_ProcessRepository_NoCleanMode(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_NO_CLEAN", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_no_clean_mode")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// In no-clean mode, we still increment pulled count
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}
}

func TestRepositoryProcessor_ProcessRepository_NoCleanModeWithFetchAllDisabled(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_NO_CLEAN", "true")
	_ = os.Setenv("GHORG_FETCH_ALL", "false")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_no_clean_fetch_all_disabled")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// In no-clean mode with fetch-all disabled, we should still process successfully
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}
	// Should not have any errors since fetch-all is skipped when disabled
	if len(stats.CloneErrors) != 0 {
		t.Errorf("Expected no errors when FETCH_ALL is disabled, got %d errors: %v", len(stats.CloneErrors), stats.CloneErrors)
	}
}

func TestRepositoryProcessor_ProcessRepository_NoCleanModeWithFetchAllEnabled(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_NO_CLEAN", "true")
	_ = os.Setenv("GHORG_FETCH_ALL", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_no_clean_fetch_all_enabled")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// In no-clean mode with fetch-all enabled, we should still process successfully
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}
	// Should not have any errors since fetch-all is enabled and mocked
	if len(stats.CloneErrors) != 0 {
		t.Errorf("Expected no errors when FETCH_ALL is enabled, got %d errors: %v", len(stats.CloneErrors), stats.CloneErrors)
	}
}

func TestRepositoryProcessor_ProcessRepository_NameCollisions(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir, err := os.MkdirTemp("", "ghorg_test_name_collisions")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		Path:        "group/subgroup/test-repo",
	}

	repoNameWithCollisions := map[string]bool{
		"test-repo": true,
	}

	processor.ProcessRepository(&repo, repoNameWithCollisions, true, "test-repo", 1)

	// Check that the repo was processed despite collisions
	stats := processor.GetStats()
	if stats.CloneCount != 1 {
		t.Errorf("Expected clone count to be 1, got %d", stats.CloneCount)
	}

	// The host path should be modified due to collision handling
	expectedPath := filepath.Join(outputDirAbsolutePath, "group_subgroup_test-repo")
	if repo.HostPath != expectedPath {
		t.Errorf("Expected host path to be modified for collisions, got %s", repo.HostPath)
	}
}

func TestRepositoryProcessor_ProcessRepository_CrossPlatformPaths(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir, err := os.MkdirTemp("", "ghorg_test_cross_platform")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	// Test with forward slashes (Unix-style)
	repoUnix := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		Path:        "group/subgroup/test-repo",
	}

	// Test with backslashes (Windows-style)
	repoWindows := scm.Repo{
		Name:        "test-repo2",
		URL:         "https://github.com/org/test-repo2",
		CloneBranch: "main",
		Path:        "group\\subgroup\\test-repo2",
	}

	repoNameWithCollisions := map[string]bool{
		"test-repo":  true,
		"test-repo2": true,
	}

	// Process Unix-style path
	processor.ProcessRepository(&repoUnix, repoNameWithCollisions, true, "test-repo", 0)
	expectedUnixPath := filepath.Join(outputDirAbsolutePath, "group_subgroup_test-repo")
	if repoUnix.HostPath != expectedUnixPath {
		t.Errorf("Expected Unix-style path to be %s, got %s", expectedUnixPath, repoUnix.HostPath)
	}

	// Process Windows-style path
	processor.ProcessRepository(&repoWindows, repoNameWithCollisions, true, "test-repo2", 1)
	expectedWindowsPath := filepath.Join(outputDirAbsolutePath, "group_subgroup_test-repo2")
	if repoWindows.HostPath != expectedWindowsPath {
		t.Errorf("Expected Windows-style path to be %s, got %s", expectedWindowsPath, repoWindows.HostPath)
	}

	stats := processor.GetStats()
	if stats.CloneCount != 2 {
		t.Errorf("Expected clone count to be 2, got %d", stats.CloneCount)
	}
}

func TestRepositoryProcessor_ProcessRepository_ArchivedDir(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir := t.TempDir()
	outputDirAbsolutePath = dir

	processor := NewRepositoryProcessor(NewExtendedMockGit())
	collisions := map[string]bool{}

	flat := scm.Repo{Name: "old", URL: "https://github.com/org/old.git", CloneBranch: "main", Path: "old", IsArchived: true}
	active := scm.Repo{Name: "live", URL: "https://github.com/org/live.git", CloneBranch: "main", Path: "live"}

	wiki := scm.Repo{Name: "old", URL: "https://github.com/org/old.wiki.git", CloneBranch: "master", Path: "old", IsWiki: true, IsArchived: true}
	snippet := scm.Repo{
		Name:            "my-snippet",
		URL:             "https://gitlab.com/org/old/-/snippets/7",
		CloneBranch:     "main",
		IsGitLabSnippet: true,
		IsArchived:      true,
		GitLabSnippetInfo: scm.GitLabSnippet{
			Title:     "my-snippet",
			ID:        "7",
			URLOfRepo: "https://gitlab.com/org/old.git",
		},
	}

	t.Setenv("GHORG_OUTPUT_DIR_ARCHIVED", "true")
	processor.ProcessRepository(&flat, collisions, false, "old", 0)
	processor.ProcessRepository(&active, collisions, false, "live", 1)
	processor.ProcessRepository(&wiki, collisions, false, "old", 2)
	processor.ProcessRepository(&snippet, collisions, false, "old", 3)
	if got, want := flat.HostPath, filepath.Join(dir, "_ghorg_archive", "old"); got != want {
		t.Errorf("flat archived path = %s, want %s", got, want)
	}
	if got, want := active.HostPath, filepath.Join(dir, "live"); got != want {
		t.Errorf("active path = %s, want %s", got, want)
	}
	if got, want := wiki.HostPath, filepath.Join(dir, "_ghorg_archive", "old.wiki"); got != want {
		t.Errorf("archived wiki path = %s, want %s", got, want)
	}
	if got, want := snippet.HostPath, filepath.Join(dir, "_ghorg_archive", "old.snippets", "my-snippet-7"); got != want {
		t.Errorf("archived snippet path = %s, want %s", got, want)
	}

	t.Setenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE", "true")
	nested := scm.Repo{Name: "old", URL: "https://gitlab.com/group/subgroup/old.git", CloneBranch: "main", Path: "group/subgroup/old", IsArchived: true}
	processor.ProcessRepository(&nested, collisions, false, "group/subgroup/old", 4)
	if got, want := nested.HostPath, filepath.Join(dir, "_ghorg_archive", "group", "subgroup", "old"); got != want {
		t.Errorf("preserved archived path = %s, want %s", got, want)
	}

	t.Setenv("GHORG_SKIP_ARCHIVED", "true")
	skipped := scm.Repo{Name: "old", URL: "https://github.com/org/old.git", CloneBranch: "main", Path: "old", IsArchived: true}
	processor.ProcessRepository(&skipped, collisions, false, "old", 5)
	if got, want := skipped.HostPath, filepath.Join(dir, "old"); got != want {
		t.Errorf("skip-archived path = %s, want %s", got, want)
	}
}

// makeFakeClone creates a directory that isGitRepository accepts, with a marker file to follow it around
func makeFakeClone(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "marker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryProcessor_MovesCloneAcrossArchiveDir(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	originalOutputDir := outputDirAbsolutePath
	defer func() { outputDirAbsolutePath = originalOutputDir }()
	dir := t.TempDir()
	outputDirAbsolutePath = dir
	t.Setenv("GHORG_OUTPUT_DIR_ARCHIVED", "true")

	processor := NewRepositoryProcessor(NewExtendedMockGit())
	collisions := map[string]bool{}
	active := filepath.Join(dir, "app")
	archived := filepath.Join(dir, "_ghorg_archive", "app")

	// Archived since the last run: the clone moves into _ghorg_archive
	makeFakeClone(t, active)
	repo := scm.Repo{Name: "app", URL: "https://github.com/org/app.git", CloneBranch: "main", Path: "app", IsArchived: true}
	processor.ProcessRepository(&repo, collisions, false, "app", 0)
	if repo.HostPath != archived {
		t.Fatalf("HostPath = %s, want %s", repo.HostPath, archived)
	}
	if _, err := os.Stat(filepath.Join(archived, "marker")); err != nil {
		t.Errorf("clone was not moved into _ghorg_archive: %v", err)
	}
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Errorf("old clone still at %s", active)
	}

	// Unarchived: it moves back
	repo = scm.Repo{Name: "app", URL: "https://github.com/org/app.git", CloneBranch: "main", Path: "app"}
	processor.ProcessRepository(&repo, collisions, false, "app", 1)
	if _, err := os.Stat(filepath.Join(active, "marker")); err != nil {
		t.Errorf("clone was not moved out of _ghorg_archive: %v", err)
	}

	// A clone already at the target is left alone, so the copy on the other side is not moved over it
	makeFakeClone(t, archived)
	repo = scm.Repo{Name: "app", URL: "https://github.com/org/app.git", CloneBranch: "main", Path: "app"}
	processor.ProcessRepository(&repo, collisions, false, "app", 2)
	if _, err := os.Stat(filepath.Join(archived, "marker")); err != nil {
		t.Errorf("clone in _ghorg_archive should stay when the target exists: %v", err)
	}

	// A directory that is not a clone is not moved
	plain := filepath.Join(dir, "notes")
	if err := os.MkdirAll(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	repo = scm.Repo{Name: "notes", URL: "https://github.com/org/notes.git", CloneBranch: "main", Path: "notes", IsArchived: true}
	processor.ProcessRepository(&repo, collisions, false, "notes", 3)
	if _, err := os.Stat(plain); err != nil {
		t.Errorf("a directory without .git was moved: %v", err)
	}
}

func TestOtherArchivePath(t *testing.T) {
	originalOutputDir := outputDirAbsolutePath
	defer func() { outputDirAbsolutePath = originalOutputDir }()
	outputDirAbsolutePath = filepath.Join(t.TempDir(), "org")
	out := outputDirAbsolutePath

	tests := []struct {
		hostPath string
		want     string
	}{
		{filepath.Join(out, "app"), filepath.Join(out, "_ghorg_archive", "app")},
		{filepath.Join(out, "_ghorg_archive", "app"), filepath.Join(out, "app")},
		{filepath.Join(out, "group", "sub", "app"), filepath.Join(out, "_ghorg_archive", "group", "sub", "app")},
		{filepath.Join(out, "_ghorg_archive", "app.snippets", "s-1"), filepath.Join(out, "app.snippets", "s-1")},
		{filepath.Join(out, "_ghorg_archive"), ""},
		{out, ""},
		{filepath.Join(filepath.Dir(out), "elsewhere"), ""},
	}
	for _, tt := range tests {
		if got := otherArchivePath(tt.hostPath); got != tt.want {
			t.Errorf("otherArchivePath(%s) = %q, want %q", tt.hostPath, got, tt.want)
		}
	}
}

func TestFindPrunableReposKeepsCloneOnOtherSideOfArchiveDir(t *testing.T) {
	originalOutputDir := outputDirAbsolutePath
	defer func() { outputDirAbsolutePath = originalOutputDir }()
	dir := t.TempDir()
	outputDirAbsolutePath = dir

	// app was archived but not moved yet (dry run, or a filter left it out of the run). gone is not on the remote.
	makeFakeClone(t, filepath.Join(dir, "app"))
	makeFakeClone(t, filepath.Join(dir, "gone"))

	prunable, err := findPrunableRepos([]string{filepath.Join(dir, "_ghorg_archive", "app")})
	if err != nil {
		t.Fatal(err)
	}
	if len(prunable) != 1 || prunable[0] != "gone" {
		t.Errorf("prunable = %v, want only gone", prunable)
	}
}

func TestRepositoryProcessor_ProcessRepository_GitLabSnippets(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir, err := os.MkdirTemp("", "ghorg_test_gitlab_snippets")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	// Test regular snippet
	repo := scm.Repo{
		Name:            "test-repo",
		URL:             "https://gitlab.com/org/test-repo",
		CloneBranch:     "main",
		IsGitLabSnippet: true,
		GitLabSnippetInfo: scm.GitLabSnippet{
			Title:     "My Snippet",
			ID:        "123",
			URLOfRepo: "https://gitlab.com/org/test-repo.git",
		},
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	expectedPath := filepath.Join(outputDirAbsolutePath, "test-repo.snippets", "My Snippet-123")
	if repo.HostPath != expectedPath {
		t.Errorf("Expected host path %s, got %s", expectedPath, repo.HostPath)
	}

	// Test root level snippet
	rootSnippetRepo := scm.Repo{
		Name:                     "root-snippet",
		URL:                      "https://gitlab.com/snippets/456",
		CloneBranch:              "main",
		IsGitLabSnippet:          true,
		IsGitLabRootLevelSnippet: true,
		GitLabSnippetInfo: scm.GitLabSnippet{
			Title: "Root Snippet",
			ID:    "456",
		},
	}

	processor.ProcessRepository(&rootSnippetRepo, repoNameWithCollisions, false, "root-snippet", 0)

	expectedRootPath := filepath.Join(outputDirAbsolutePath, "_ghorg_root_level_snippets", "Root Snippet-456")
	if rootSnippetRepo.HostPath != expectedRootPath {
		t.Errorf("Expected host path %s, got %s", expectedRootPath, rootSnippetRepo.HostPath)
	}

	stats := processor.GetStats()
	if stats.CloneCount != 2 {
		t.Errorf("Expected clone count to be 2, got %d", stats.CloneCount)
	}
}

func TestRepositoryProcessor_GetStats(t *testing.T) {
	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	// Add some stats manually
	processor.addError(nil, "test error")
	processor.addInfo(nil, "test info")

	stats := processor.GetStats()

	if len(stats.CloneErrors) != 1 {
		t.Errorf("Expected 1 clone error, got %d", len(stats.CloneErrors))
	}

	if stats.CloneErrors[0] != "test error" {
		t.Errorf("Expected error message 'test error', got '%s'", stats.CloneErrors[0])
	}

	if len(stats.CloneInfos) != 1 {
		t.Errorf("Expected 1 clone info, got %d", len(stats.CloneInfos))
	}

	if stats.CloneInfos[0] != "test info" {
		t.Errorf("Expected info message 'test info', got '%s'", stats.CloneInfos[0])
	}
}

func TestRepositoryProcessor_ThreadSafety(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir, err := os.MkdirTemp("", "ghorg_test_thread_safety")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	// Simulate concurrent access
	numGoroutines := 10
	done := make(chan bool, numGoroutines)

	for i := 0; i < numGoroutines; i++ {
		go func(index int) {
			processor.addError(nil, "error "+string(rune(index)))
			processor.addInfo(nil, "info "+string(rune(index)))
			done <- true
		}(i)
	}

	// Wait for all goroutines to complete
	for i := 0; i < numGoroutines; i++ {
		<-done
	}

	stats := processor.GetStats()
	if len(stats.CloneErrors) != numGoroutines {
		t.Errorf("Expected %d clone errors, got %d", numGoroutines, len(stats.CloneErrors))
	}

	if len(stats.CloneInfos) != numGoroutines {
		t.Errorf("Expected %d clone infos, got %d", numGoroutines, len(stats.CloneInfos))
	}
}

func TestRepositoryProcessor_SetTotalDuration(t *testing.T) {
	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	// Test setting timing
	processor.SetTotalDuration(42)

	stats := processor.GetStats()
	if stats.TotalDurationSeconds != 42 {
		t.Errorf("Expected total duration to be 42, got %d", stats.TotalDurationSeconds)
	}
}

func TestRepositoryProcessor_SetTotalDuration_ThreadSafety(t *testing.T) {
	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	// Test concurrent timing updates
	numGoroutines := 10
	done := make(chan bool, numGoroutines)

	for i := 0; i < numGoroutines; i++ {
		go func(index int) {
			processor.SetTotalDuration(index * 10)
			done <- true
		}(i)
	}

	// Wait for all goroutines to complete
	for i := 0; i < numGoroutines; i++ {
		<-done
	}

	// The final value should be one of the set values (race condition, but still valid)
	stats := processor.GetStats()
	validValues := make(map[int]bool)
	for i := 0; i < numGoroutines; i++ {
		validValues[i*10] = true
	}

	if !validValues[stats.TotalDurationSeconds] {
		t.Errorf("Expected total duration to be one of the set values, got %d", stats.TotalDurationSeconds)
	}
}

func TestCloneStats_NewStruct(t *testing.T) {
	stats := CloneStats{
		CloneCount:           5,
		PulledCount:          3,
		UpdateRemoteCount:    2,
		NewCommits:           10,
		UntouchedPrunes:      1,
		TotalDurationSeconds: 120,
		CloneInfos:           []string{"info1", "info2"},
		CloneErrors:          []string{"error1"},
	}

	// Verify all fields are properly set
	if stats.CloneCount != 5 {
		t.Errorf("Expected CloneCount to be 5, got %d", stats.CloneCount)
	}
	if stats.PulledCount != 3 {
		t.Errorf("Expected PulledCount to be 3, got %d", stats.PulledCount)
	}
	if stats.UpdateRemoteCount != 2 {
		t.Errorf("Expected UpdateRemoteCount to be 2, got %d", stats.UpdateRemoteCount)
	}
	if stats.NewCommits != 10 {
		t.Errorf("Expected NewCommits to be 10, got %d", stats.NewCommits)
	}
	if stats.UntouchedPrunes != 1 {
		t.Errorf("Expected UntouchedPrunes to be 1, got %d", stats.UntouchedPrunes)
	}
	if stats.TotalDurationSeconds != 120 {
		t.Errorf("Expected TotalDurationSeconds to be 120, got %d", stats.TotalDurationSeconds)
	}
	if len(stats.CloneInfos) != 2 {
		t.Errorf("Expected 2 CloneInfos, got %d", len(stats.CloneInfos))
	}
	if len(stats.CloneErrors) != 1 {
		t.Errorf("Expected 1 CloneError, got %d", len(stats.CloneErrors))
	}
}

func TestRepositoryProcessor_ProtectLocal_SkipsDirtyRepo(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_dirty")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnDirtyStatus = true
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Should not be pulled because it has uncommitted changes
	if stats.PulledCount != 0 {
		t.Errorf("Expected pulled count to be 0, got %d", stats.PulledCount)
	}
	// Should be counted as protected
	if stats.ProtectedCount != 1 {
		t.Errorf("Expected protected count to be 1, got %d", stats.ProtectedCount)
	}
	// Verify GetProtectedRepos returns the repo
	protectedRepos := processor.GetProtectedRepos()
	if len(protectedRepos) != 1 {
		t.Errorf("Expected 1 protected repo, got %d", len(protectedRepos))
	}
}

func TestRepositoryProcessor_ProtectLocal_SkipsRepoThatCannotBeChecked(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	mockGit := NewExtendedMockGit()
	mockGit.shouldFailShortStatus = true
	processor := NewRepositoryProcessor(mockGit)

	outputDirAbsolutePath = t.TempDir()
	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
	}
	if err := os.MkdirAll(filepath.Join(outputDirAbsolutePath, "test-repo"), 0755); err != nil {
		t.Fatal(err)
	}

	processor.ProcessRepository(&repo, make(map[string]bool), false, "test-repo", 0)

	if mockGit.cleanCalled || mockGit.resetCalled {
		t.Errorf("Expected no git clean or git reset, got clean %v and reset %v", mockGit.cleanCalled, mockGit.resetCalled)
	}
	stats := processor.GetStats()
	if stats.PulledCount != 0 {
		t.Errorf("Expected pulled count to be 0, got %d", stats.PulledCount)
	}
	if len(stats.CloneErrors) != 1 {
		t.Errorf("Expected 1 clone error, got %v", stats.CloneErrors)
	}
}

func TestRepositoryProcessor_ProtectLocal_SkipsUnpushedCommits(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_unpushed")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnUnpushedCommits = true
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Should not be pulled because it has unpushed commits
	if stats.PulledCount != 0 {
		t.Errorf("Expected pulled count to be 0, got %d", stats.PulledCount)
	}
	// Should be counted as protected
	if stats.ProtectedCount != 1 {
		t.Errorf("Expected protected count to be 1, got %d", stats.ProtectedCount)
	}
}

func TestRepositoryProcessor_ProtectLocal_SkipsUnpushedCommitsOnCloneBranch(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_clone_branch")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	// On a clean feature branch, with unpushed commits on main
	mockGit := NewExtendedMockGit()
	mockGit.currentBranch = "feature"
	mockGit.unpushedRef = "refs/heads/main"
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	if stats.PulledCount != 0 {
		t.Errorf("Expected pulled count to be 0, got %d", stats.PulledCount)
	}
	if stats.ProtectedCount != 1 {
		t.Errorf("Expected protected count to be 1, got %d", stats.ProtectedCount)
	}
}

func TestRepositoryProcessor_ProtectLocal_AllowsCleanRepo(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_clean")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	// Neither dirty status nor unpushed commits - repo is clean
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Should be pulled because repo is clean
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}
	// Should not be counted as protected
	if stats.ProtectedCount != 0 {
		t.Errorf("Expected protected count to be 0, got %d", stats.ProtectedCount)
	}
}

func TestRepositoryProcessor_ProtectLocal_BypassedInBackupMode(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
	_ = os.Setenv("GHORG_BACKUP", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_backup")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnDirtyStatus = true // Would normally be skipped
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Backup mode is safe, so protect-local check is bypassed
	if stats.UpdateRemoteCount != 1 {
		t.Errorf("Expected update remote count to be 1, got %d", stats.UpdateRemoteCount)
	}
	// Should not be counted as protected since backup mode is already safe
	if stats.ProtectedCount != 0 {
		t.Errorf("Expected protected count to be 0, got %d", stats.ProtectedCount)
	}
}

func TestRepositoryProcessor_ProtectLocal_BypassedInNoCleanMode(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
	_ = os.Setenv("GHORG_NO_CLEAN", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_no_clean")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnDirtyStatus = true // Would normally be skipped
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// No-clean mode is safe, so protect-local check is bypassed
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}
	// Should not be counted as protected since no-clean mode is already safe
	if stats.ProtectedCount != 0 {
		t.Errorf("Expected protected count to be 0, got %d", stats.ProtectedCount)
	}
}

func TestRepositoryProcessor_ProtectLocal_DisabledByDefault(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	// GHORG_PROTECT_LOCAL is NOT set

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_disabled")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnDirtyStatus = true // Would be skipped if protect-local was enabled
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Should be pulled because protect-local is not enabled
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}
	// Should not be counted as protected
	if stats.ProtectedCount != 0 {
		t.Errorf("Expected protected count to be 0, got %d", stats.ProtectedCount)
	}
}

func TestRepositoryProcessor_ProtectLocal_NewRepoNotAffected(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	// Set up temporary directory (no existing repo)
	dir, err := os.MkdirTemp("", "ghorg_test_protect_local_new_repo")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// New repos should be cloned regardless of protect-local
	if stats.CloneCount != 1 {
		t.Errorf("Expected clone count to be 1, got %d", stats.CloneCount)
	}
	// Should not be counted as protected
	if stats.ProtectedCount != 0 {
		t.Errorf("Expected protected count to be 0, got %d", stats.ProtectedCount)
	}
}

func TestRepositoryProcessor_HasLocalChanges(t *testing.T) {
	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    "/tmp/test-repo",
	}

	// Test clean repo
	hasChanges, reason, err := processor.hasLocalChanges(&repo)
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if hasChanges {
		t.Error("Expected hasChanges to be false for clean repo")
	}
	if reason != "" {
		t.Errorf("Expected empty reason, got %s", reason)
	}

	// Test dirty status
	mockGit.shouldReturnDirtyStatus = true
	hasChanges, reason, err = processor.hasLocalChanges(&repo)
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if !hasChanges {
		t.Error("Expected hasChanges to be true for dirty repo")
	}
	if reason != "uncommitted changes" {
		t.Errorf("Expected reason to be 'uncommitted changes', got %s", reason)
	}

	// Test unpushed commits (reset dirty status first)
	mockGit.shouldReturnDirtyStatus = false
	mockGit.shouldReturnUnpushedCommits = true
	hasChanges, reason, err = processor.hasLocalChanges(&repo)
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}
	if !hasChanges {
		t.Error("Expected hasChanges to be true for repo with unpushed commits")
	}
	if reason != "unpushed commits" {
		t.Errorf("Expected reason to be 'unpushed commits', got %s", reason)
	}
}

func TestRepositoryProcessor_AddProtected(t *testing.T) {
	mockGit := NewExtendedMockGit()
	processor := NewRepositoryProcessor(mockGit)

	// Add protected repos
	processor.addProtected("/tmp/repo1")
	processor.addProtected("/tmp/repo2")

	stats := processor.GetStats()
	if stats.ProtectedCount != 2 {
		t.Errorf("Expected protected count to be 2, got %d", stats.ProtectedCount)
	}

	protectedRepos := processor.GetProtectedRepos()
	if len(protectedRepos) != 2 {
		t.Errorf("Expected 2 protected repos, got %d", len(protectedRepos))
	}
	if protectedRepos[0] != "/tmp/repo1" {
		t.Errorf("Expected first protected repo to be '/tmp/repo1', got %s", protectedRepos[0])
	}
	if protectedRepos[1] != "/tmp/repo2" {
		t.Errorf("Expected second protected repo to be '/tmp/repo2', got %s", protectedRepos[1])
	}
}

func TestRepositoryProcessor_ProtectLocal_RestoresBranchWhenDifferent(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_restore_branch")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.currentBranch = "feature-branch" // On a different branch than default
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Should be pulled because repo is clean
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}

	// CheckoutBranch should have been called to restore the original branch
	if !mockGit.checkoutBranchCalled {
		t.Error("Expected CheckoutBranch to be called to restore original branch")
	}
	if mockGit.checkoutBranchArg != "feature-branch" {
		t.Errorf("Expected CheckoutBranch to be called with 'feature-branch', got '%s'", mockGit.checkoutBranchArg)
	}
}

func TestRepositoryProcessor_ProtectLocal_RestoresBranchAfterFailure(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
	_ = os.Setenv("GHORG_FETCH_GIT_LFS", "true")

	tests := map[string]func(*ExtendedMockGitClient){
		"pull fails":         func(g *ExtendedMockGitClient) { g.shouldFailPull = true },
		"lfs fetch fails":    func(g *ExtendedMockGitClient) { g.shouldFailLfsFetch = true },
		"origin reset fails": func(g *ExtendedMockGitClient) { g.shouldFailSetOrigin = true },
	}

	for name, fail := range tests {
		t.Run(name, func(t *testing.T) {
			mockGit := NewExtendedMockGit()
			mockGit.currentBranch = "feature-branch"
			fail(mockGit)
			processor := NewRepositoryProcessor(mockGit)

			repo := scm.Repo{
				Name:        "test-repo",
				URL:         "https://github.com/org/test-repo",
				CloneBranch: "main",
				HostPath:    t.TempDir(),
			}

			if processor.handleExistingRepository(&repo, &RepoResult{}) {
				t.Error("Expected handleExistingRepository to report a failure")
			}

			stats := processor.GetStats()
			if len(stats.CloneErrors) != 1 {
				t.Errorf("Expected 1 clone error, got %v", stats.CloneErrors)
			}
			if stats.PulledCount != 0 {
				t.Errorf("Expected pulled count to be 0, got %d", stats.PulledCount)
			}
			if mockGit.checkoutBranchArg != "feature-branch" {
				t.Errorf("Expected CheckoutBranch to be called with 'feature-branch', got '%s'", mockGit.checkoutBranchArg)
			}
		})
	}
}

func TestRepositoryProcessor_ProtectLocal_NoRestoreWhenOnDefaultBranch(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_no_restore_default")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.currentBranch = "main" // Already on default branch
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Should be pulled because repo is clean
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}

	// CheckoutBranch should NOT have been called (already on default branch)
	if mockGit.checkoutBranchCalled {
		t.Error("Expected CheckoutBranch NOT to be called when already on default branch")
	}
}

func TestRepositoryProcessor_ProtectLocal_NoRestoreWhenDisabled(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	// GHORG_PROTECT_LOCAL is NOT set

	// Set up temporary directory with existing repo
	dir, err := os.MkdirTemp("", "ghorg_test_no_restore_disabled")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Create existing repo directory
	repoDir := filepath.Join(dir, "test-repo")
	err = os.MkdirAll(repoDir, 0755)
	if err != nil {
		t.Fatal(err)
	}

	mockGit := NewExtendedMockGit()
	mockGit.currentBranch = "feature-branch" // On a different branch
	processor := NewRepositoryProcessor(mockGit)

	repo := scm.Repo{
		Name:        "test-repo",
		URL:         "https://github.com/org/test-repo",
		CloneBranch: "main",
		HostPath:    repoDir,
	}

	repoNameWithCollisions := make(map[string]bool)
	processor.ProcessRepository(&repo, repoNameWithCollisions, false, "test-repo", 0)

	stats := processor.GetStats()
	// Should be pulled
	if stats.PulledCount != 1 {
		t.Errorf("Expected pulled count to be 1, got %d", stats.PulledCount)
	}

	// CheckoutBranch should NOT have been called (protect-local is disabled)
	if mockGit.checkoutBranchCalled {
		t.Error("Expected CheckoutBranch NOT to be called when protect-local is disabled")
	}
}

// newPrivateRemote serves the fixture's origin over HTTP and refuses requests without a token. It returns the clone
// URL without and with the token.
func newPrivateRemote(t *testing.T, f *pullFixture) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("git http-backend is not run as CGI on Windows")
	}
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_ASKPASS", "")
	t.Setenv("SSH_ASKPASS", "")

	backend := &cgi.Handler{
		Path: filepath.Join(mustGit(t, f.base, "--exec-path"), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + f.base, "GIT_HTTP_EXPORT_ALL=1"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, token, _ := r.BasicAuth(); token != "fake-token" {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	url := server.URL + "/origin.git"
	return url, strings.Replace(url, "http://", "http://user:fake-token@", 1)
}

// lfsOriginGit records the origin URL that Git LFS would fetch from, since git-lfs may not be installed.
type lfsOriginGit struct {
	git.GitClient
	t      *testing.T
	origin string
}

func (g *lfsOriginGit) LfsFetchAll(repo scm.Repo) error {
	g.origin = mustGit(g.t, repo.HostPath, "remote", "get-url", "origin")
	return nil
}

func TestRepositoryProcessor_FetchAllKeepsCredentialsForUpdate(t *testing.T) {
	for _, tc := range []struct {
		name, noClean, branch string
	}{
		{"pull", "false", "main"},
		{"pull missing branch", "false", "does-not-exist"},
		{"no clean", "true", "main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer UnsetEnv("GHORG_")()
			t.Setenv("GHORG_FETCH_ALL", "true")
			t.Setenv("GHORG_FETCH_GIT_LFS", "true")
			t.Setenv("GHORG_NO_CLEAN", tc.noClean)

			f := newPullFixture(t)
			url, cloneURL := newPrivateRemote(t, f)
			mustGit(t, f.work, "remote", "set-url", "origin", url)
			f.pushUpstream("main", "update.txt")

			gitter := &lfsOriginGit{t: t}
			processor := NewRepositoryProcessor(gitter)
			repo := scm.Repo{Name: "work", HostPath: f.work, URL: url, CloneURL: cloneURL, CloneBranch: tc.branch}
			success := processor.handleExistingRepository(&repo, &RepoResult{})

			if got := mustGit(t, f.work, "remote", "get-url", "origin"); got != url {
				t.Errorf("got origin %q after the update, want %q", got, url)
			}
			if tc.branch != "main" {
				// Listing the remote heads needs credentials, without them git exits 128
				if success || len(processor.stats.CloneErrors) != 1 || strings.Contains(processor.stats.CloneErrors[0], "128") {
					t.Fatalf("want one error about the missing branch, got success %v, errors %q", success, processor.stats.CloneErrors)
				}
				return
			}
			if !success {
				t.Fatalf("update failed: %q", processor.stats.CloneErrors)
			}
			if gitter.origin != cloneURL {
				t.Errorf("got origin %q during the Git LFS fetch, want %q", gitter.origin, cloneURL)
			}
			if f.workRef("origin/main") != f.originRef("main") {
				t.Error("the new commit was not fetched")
			}
			if tc.noClean != "true" && f.workRef("main") != f.originRef("main") {
				t.Error("main was not updated to origin")
			}
		})
	}
}

func TestRepositoryProcessor_FetchAllFailureRemovesCredentials(t *testing.T) {
	for _, noClean := range []string{"false", "true"} {
		t.Run("no clean "+noClean, func(t *testing.T) {
			defer UnsetEnv("GHORG_")()
			t.Setenv("GHORG_FETCH_ALL", "true")
			t.Setenv("GHORG_NO_CLEAN", noClean)

			f := newPullFixture(t)
			url, cloneURL := newPrivateRemote(t, f)
			cloneURL = strings.Replace(cloneURL, "fake-token", "wrong-token", 1)
			processor := NewRepositoryProcessor(git.NewGit())
			repo := scm.Repo{Name: "work", HostPath: f.work, URL: url, CloneURL: cloneURL, CloneBranch: "main"}

			if processor.handleExistingRepository(&repo, &RepoResult{}) {
				t.Fatal("expected the fetch to be refused")
			}
			if got := mustGit(t, f.work, "remote", "get-url", "origin"); got != url {
				t.Errorf("got origin %q after a failed fetch, want %q", got, url)
			}
		})
	}
}
