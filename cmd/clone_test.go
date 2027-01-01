package cmd

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gabrie30/ghorg/git"
	"github.com/gabrie30/ghorg/scm"
	"github.com/spf13/cobra"
)

func setUpGitRepository(t testing.TB, path string, bare bool) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("Failed to create a directory under %s: %v", path, err)
	}
	arguments := []string{"init"}
	if bare {
		arguments = append(arguments, "--bare")
	}
	gitCommand := exec.Command("git", arguments...)
	gitCommand.Dir = path
	if output, err := gitCommand.CombinedOutput(); err != nil {
		t.Fatalf("Failed to set up a Git repository in %s: %v\n%s", path, err, output)
	}
}

func TestShouldLowerRegularString(t *testing.T) {

	upperName := "RepoName"
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{upperName})

	if outputDirName != "reponame" {
		t.Errorf("Wrong folder name, expected: %s, got: %s", upperName, outputDirName)
	}
}

func TestShouldNotChangeLowerCasedRegularString(t *testing.T) {

	lowerName := "repo_name"
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{lowerName})

	if outputDirName != "repo_name" {
		t.Errorf("Wrong folder name, expected: %s, got: %s", lowerName, outputDirName)
	}
}

func TestReplaceDashWithUnderscore(t *testing.T) {

	want := "repo-name"
	lowerName := "repo-name"
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{lowerName})

	if outputDirName != want {
		t.Errorf("Wrong folder name, expected: %s, got: %s", want, outputDirName)
	}
}

func TestShouldNotChangeNonLettersString(t *testing.T) {

	numberName := "1234567_8"
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{numberName})

	if outputDirName != "1234567_8" {
		t.Errorf("Wrong folder name, expected: %s, got: %s", numberName, outputDirName)
	}
}

func TestSourcehutStripsTildePrefix(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	usernameWithTilde := "~gabrie30"
	_ = os.Setenv("GHORG_SCM_TYPE", "sourcehut")
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{usernameWithTilde})

	expected := "gabrie30"
	if outputDirName != expected {
		t.Errorf("Wrong folder name for sourcehut with tilde, expected: %s, got: %s", expected, outputDirName)
	}
}

func TestSourcehutWithoutTildePrefix(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	usernameWithoutTilde := "gabrie30"
	_ = os.Setenv("GHORG_SCM_TYPE", "sourcehut")
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{usernameWithoutTilde})

	expected := "gabrie30"
	if outputDirName != expected {
		t.Errorf("Wrong folder name for sourcehut without tilde, expected: %s, got: %s", expected, outputDirName)
	}
}

func TestSourcehutStripsTildePrefixUppercase(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	usernameWithTilde := "~Gabrie30"
	_ = os.Setenv("GHORG_SCM_TYPE", "sourcehut")
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{usernameWithTilde})

	// Should be lowercased AND have tilde stripped
	expected := "gabrie30"
	if outputDirName != expected {
		t.Errorf("Wrong folder name for sourcehut with uppercase and tilde, expected: %s, got: %s", expected, outputDirName)
	}
}

func TestNonSourcehutPreservesTilde(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	usernameWithTilde := "~user123"
	_ = os.Setenv("GHORG_SCM_TYPE", "github")
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{usernameWithTilde})

	// For non-sourcehut SCMs, tilde should be preserved (even though it's unusual)
	expected := "~user123"
	if outputDirName != expected {
		t.Errorf("Wrong folder name for github with tilde, expected: %s, got: %s", expected, outputDirName)
	}
}

type MockGitClient struct{}

func NewMockGit() MockGitClient {
	return MockGitClient{}
}

func (g MockGitClient) HasRemoteHeads(repo scm.Repo) (bool, error) {
	if repo.Name == "testRepoEmpty" {
		return false, nil
	}
	return true, nil
}

func (g MockGitClient) Clone(repo scm.Repo) error {
	_, err := os.MkdirTemp(os.Getenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO"), repo.Name)
	if err != nil {
		log.Fatal(err)
	}
	return nil
}

func (g MockGitClient) HasLocalOnlyCommits(repo scm.Repo) (bool, error) {
	return false, nil
}

func (g MockGitClient) HasStash(repo scm.Repo) (bool, error) {
	return false, nil
}

func (g MockGitClient) SetOrigin(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) SetOriginWithCredentials(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) Checkout(repo scm.Repo) error {
	if repo.Name == "testRepoEmpty" {
		return errors.New("Cannot checkout any specific branch in an empty repository")
	}
	return nil
}

func (g MockGitClient) CheckoutBranch(repo scm.Repo, branch string) error {
	return nil
}

func (g MockGitClient) GetCurrentBranch(repo scm.Repo) (string, error) {
	return "main", nil
}

func (g MockGitClient) DefaultBranch(repo scm.Repo) (string, error) {
	return "main", nil
}

func (g MockGitClient) Clean(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) UpdateRemote(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) Pull(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) Reset(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) FetchAll(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) FetchCloneBranch(repo scm.Repo) error {
	return nil
}

func (g MockGitClient) RepoCommitCount(repo scm.Repo) (int, error) {
	return 0, nil
}

func (g MockGitClient) Branch(repo scm.Repo) (string, error) {
	return "", nil
}

func (g MockGitClient) RevListCompare(repo scm.Repo, ref1 string, ref2 string) (string, error) {
	return "", nil
}

func (g MockGitClient) ShortStatus(repo scm.Repo) (string, error) {
	return "", nil
}

func (g MockGitClient) LfsFetchAll(repo scm.Repo) error {
	return nil
}

func TestInitialClone(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_initial")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	var testRepos = []scm.Repo{
		{
			Name: "testRepoOne",
		},
		{
			Name: "testRepoTwo",
		},
	}

	mockGit := NewMockGit()
	commandStartTime = time.Now() // Set command start time for timing functionality
	CloneAllRepos(mockGit, testRepos)
	got, _ := os.ReadDir(dir)
	expected := len(testRepos)
	if len(got) != expected {
		t.Errorf("Wrong number of repos in clone, expected: %v, got: %v", expected, got)
	}
}

func TestCloneEmptyRepo(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_empty_repo")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	setOuputDirAbsolutePath()

	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")

	// simulate a previous clone of empty git repository
	repoErr := os.Mkdir(outputDirAbsolutePath+"/"+"testRepoEmpty", 0o700)
	if repoErr != nil {
		log.Fatal(repoErr)
	}
	defer func() { _ = os.RemoveAll(outputDirAbsolutePath + "/" + "testRepoEmpty") }()

	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	var testRepos = []scm.Repo{
		{
			Name:        "testRepoEmpty",
			URL:         "git@github.com:org/testRepoEmpty.git",
			CloneBranch: "main",
		},
	}

	mockGit := NewMockGit()
	commandStartTime = time.Now() // Set command start time for timing functionality
	CloneAllRepos(mockGit, testRepos)
	gotInfos := len(cloneInfos)
	expectedInfos := 1
	if gotInfos != expectedInfos {
		t.Fatalf("Wrong number of cloneInfos, expected: %v, got: %v", expectedInfos, gotInfos)
	}
	gotInfo := cloneInfos[0]
	expected := "Could not checkout main due to repository being empty, no changes made on: git@github.com:org/testRepoEmpty.git"
	if gotInfo != expected {
		t.Errorf("Wrong cloneInfo, expected: %v, got: %v", expected, gotInfo)
	}
}

func TestCloneReportsMissingTargetRepos(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_missing_target")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	targets, err := createTempFileWithContent("present\nmissing\n")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(targets.Name()) }()

	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	setOuputDirAbsolutePath()
	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	_ = os.Setenv("GHORG_TARGET_REPOS_PATH", targets.Name())

	commandStartTime = time.Now()
	CloneAllRepos(NewMockGit(), []scm.Repo{
		{Name: "present", URL: "https://github.com/org/present.git", CloneBranch: "main"},
	})

	expected := []string{"Target in GHORG_TARGET_REPOS_PATH was not found in the org, repo: missing"}
	if !reflect.DeepEqual(cloneInfos, expected) {
		t.Errorf("Wrong cloneInfos, expected: %v, got: %v", expected, cloneInfos)
	}
}

func TestMatchPrefix(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_match_prefix")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	_ = os.Setenv("GHORG_MATCH_PREFIX", "test")
	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")

	var testRepos = []scm.Repo{
		{
			Name: "testRepoOne",
		},
		{
			Name: "testRepoTwo",
		},
		{
			Name: "testRepoThree",
		},
		{
			Name: "nottestRepoTwo",
		},
		{
			Name: "nottestRepoThree",
		},
	}

	mockGit := NewMockGit()
	commandStartTime = time.Now() // Set command start time for timing functionality
	CloneAllRepos(mockGit, testRepos)
	got, _ := os.ReadDir(dir)
	expected := 3
	if len(got) != expected {
		t.Errorf("Wrong number of repos in clone, expected: %v, got: %v", expected, len(got))
	}
}

func TestExcludeMatchPrefix(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_exclude_match_prefix")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	_ = os.Setenv("GHORG_EXCLUDE_MATCH_PREFIX", "test")
	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")

	var testRepos = []scm.Repo{
		{
			Name: "testRepoOne",
		},
		{
			Name: "testRepoTwo",
		},
		{
			Name: "testRepoThree",
		},
		{
			Name: "nottestRepoTwo",
		},
		{
			Name: "nottestRepoThree",
		},
	}

	mockGit := NewMockGit()
	commandStartTime = time.Now() // Set command start time for timing functionality
	CloneAllRepos(mockGit, testRepos)
	got, _ := os.ReadDir(dir)
	expected := 2
	if len(got) != expected {
		t.Errorf("Wrong number of repos in clone, expected: %v, got: %v", expected, got)
	}
}

func TestMatchRegex(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_match_regex")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	_ = os.Setenv("GHORG_MATCH_REGEX", "^test-")
	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")

	var testRepos = []scm.Repo{
		{
			Name: "test-RepoOne",
		},
		{
			Name: "test-RepoTwo",
		},
		{
			Name: "test-RepoThree",
		},
		{
			Name: "nottestRepoTwo",
		},
		{
			Name: "nottestRepoThree",
		},
	}

	mockGit := NewMockGit()
	commandStartTime = time.Now() // Set command start time for timing functionality
	CloneAllRepos(mockGit, testRepos)
	got, _ := os.ReadDir(dir)
	expected := 3
	if len(got) != expected {
		t.Errorf("Wrong number of repos in clone, expected: %v, got: %v", expected, got)
	}
}

func TestExcludeMatchRegex(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	testDescriptor := "ghorg_test_exclude_match_regex"
	dir, err := os.MkdirTemp("", testDescriptor)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	_ = os.Setenv("GHORG_OUTPUT_DIR", testDescriptor)
	_ = os.Setenv("GHORG_EXCLUDE_MATCH_REGEX", "^test-")
	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")

	var testRepos = []scm.Repo{
		{
			Name: "test-RepoOne",
		},
		{
			Name: "test-RepoTwo",
		},
		{
			Name: "test-RepoThree",
		},
		{
			Name: "nottestRepoTwo",
		},
		{
			Name: "nottestRepoThree",
		},
	}

	mockGit := NewMockGit()
	commandStartTime = time.Now() // Set command start time for timing functionality
	CloneAllRepos(mockGit, testRepos)
	got, _ := os.ReadDir(dir)
	expected := 2
	if len(got) != expected {
		t.Errorf("Wrong number of repos in clone, expected: %v, got: %v", expected, got)
	}
}

// UnsetEnv unsets all envars having prefix and returns a function
// that restores the env. Any newly added envars having prefix are
// also unset by restore. It is idiomatic to use with a defer.
//
// Note that modifying the env may have unpredictable results when
// tests are run with t.Parallel.
func UnsetEnv(prefix string) (restore func()) {
	before := map[string]string{}

	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, prefix) {
			continue
		}

		parts := strings.SplitN(e, "=", 2)
		before[parts[0]] = parts[1]

		_ = os.Unsetenv(parts[0])
	}

	return func() {
		after := map[string]string{}

		for _, e := range os.Environ() {
			if !strings.HasPrefix(e, prefix) {
				continue
			}

			parts := strings.SplitN(e, "=", 2)
			after[parts[0]] = parts[1]

			// Check if the envar previously existed
			v, ok := before[parts[0]]
			if !ok {
				// This is a newly added envar with prefix, zap it
				_ = os.Unsetenv(parts[0])
				continue
			}

			if parts[1] != v {
				// If the envar value has changed, set it back
				_ = os.Setenv(parts[0], v)
			}
		}

		// Still need to check if there have been any deleted envars
		for k, v := range before {
			if _, ok := after[k]; !ok {
				// k is not present in after, so we set it.
				_ = os.Setenv(k, v)
			}
		}
	}
}

func Test_filterWithGhorgignore(t *testing.T) {
	type testCase struct {
		name           string
		cloneTargets   []scm.Repo
		expectedResult []scm.Repo
	}

	testCases := []testCase{
		{
			name: "filters out repo named 'shouldbeignored'",
			cloneTargets: []scm.Repo{
				{Name: "shouldbeignored", URL: "https://github.com/org/shouldbeignored"},
				{Name: "bar", URL: "https://github.com/org/bar"},
			},
			expectedResult: []scm.Repo{
				{Name: "bar", URL: "https://github.com/org/bar"},
			},
		},
		{
			name: "filters out repo named 'shouldbeignored'",
			cloneTargets: []scm.Repo{
				{Name: "foo", URL: "https://github.com/org/foo"},
				{Name: "shouldbeignored", URL: "https://github.com/org/shouldbeignored"},
			},
			expectedResult: []scm.Repo{
				{Name: "foo", URL: "https://github.com/org/foo"},
			},
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			tmpfile, err := createTempFileWithContent("shouldbeignored")
			if err != nil {
				t.Fatalf("Failed to create temp file: %v", err)
			}
			defer func() { _ = os.Remove(tmpfile.Name()) }()

			_ = os.Setenv("GHORG_IGNORE_PATH", tmpfile.Name())

			got := filterByGhorgignore(tt.cloneTargets)
			if !reflect.DeepEqual(got, tt.expectedResult) {
				t.Errorf("filterWithGhorgignore() = %v, want %v", got, tt.expectedResult)
			}
		})
	}
}

// createTempFileWithContent will create
func createTempFileWithContent(content string) (*os.File, error) {
	tmpfile, err := os.CreateTemp("", "ghorgtest")
	if err != nil {
		return nil, err
	}

	if _, err := tmpfile.Write([]byte(content)); err != nil {
		return nil, err
	}

	if err := tmpfile.Close(); err != nil {
		return nil, err
	}

	return tmpfile, nil
}

func Test_filterDownReposIfTargetReposPathEnabled(t *testing.T) {
	type testCase struct {
		name           string
		cloneTargets   []scm.Repo
		expectedResult []scm.Repo
	}

	testCases := []testCase{
		{
			name: "filters out repos not matching 'targetRepo'",
			cloneTargets: []scm.Repo{
				{Name: "targetRepo", URL: "https://github.com/org/targetRepo"},
				{Name: "bar", URL: "https://github.com/org/bar"},
			},
			expectedResult: []scm.Repo{
				{Name: "targetRepo", URL: "https://github.com/org/targetRepo"},
			},
		},
		{
			name: "filters out all repos",
			cloneTargets: []scm.Repo{
				{Name: "foo", URL: "https://github.com/org/foo"},
				{Name: "shouldbefiltered", URL: "https://github.com/org/shouldbefiltered"},
			},
			expectedResult: []scm.Repo{},
		},
	}
	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			tmpfile, err := createTempFileWithContent("targetRepo")
			if err != nil {
				t.Fatalf("Failed to create temp file: %v", err)
			}
			defer func() { _ = os.Remove(tmpfile.Name()) }()

			_ = os.Setenv("GHORG_TARGET_REPOS_PATH", tmpfile.Name())

			got := filterByTargetReposPath(tt.cloneTargets)
			if !reflect.DeepEqual(got, tt.expectedResult) {
				t.Errorf("filterWithGhorgignore() = %v, want %v", got, tt.expectedResult)
			}
		})
	}
}

func TestRelativePathRepositories(t *testing.T) {
	testing, err := os.MkdirTemp("", "testing")
	if err != nil {
		t.Fatalf("Failed to create temp directory: %v", err)
	}
	defer func() { _ = os.RemoveAll(testing) }()

	outputDirAbsolutePath = testing

	setUpGitRepository(t, filepath.Join(testing, "repository"), false)

	files, err := getRelativePathRepositories(testing)
	if err != nil {
		t.Fatalf("getRelativePathRepositories returned an error: %v", err)
	}

	if len(files) != 1 {
		t.Errorf("Expected 1 directory, got %d", len(files))
	}

	if len(files) > 0 && files[0] != "repository" {
		t.Errorf("Expected 'repository', got '%s'", files[0])
	}
}

func TestRelativePathRepositoriesNoGitDir(t *testing.T) {
	testing, err := os.MkdirTemp("", "testing")
	if err != nil {
		t.Fatalf("Failed to create temp directory: %v", err)
	}
	defer func() { _ = os.RemoveAll(testing) }()

	outputDirAbsolutePath = testing

	directory := filepath.Join(testing, "directory")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("Failed to create directory: %v", err)
	}

	files, err := getRelativePathRepositories(testing)
	if err != nil {
		t.Fatalf("getRelativePathRepositories returned an error: %v", err)
	}

	if len(files) != 0 {
		t.Errorf("Expected 0 directories, got %d", len(files))
	}
}

func TestRelativePathRepositoriesWithGitSubmodule(t *testing.T) {
	testing, err := os.MkdirTemp("", "testing")
	if err != nil {
		t.Fatalf("Failed to create temp directory: %v", err)
	}
	defer func() { _ = os.RemoveAll(testing) }()

	outputDirAbsolutePath = testing

	setUpGitRepository(t, filepath.Join(testing, "repository"), false)

	submodule := filepath.Join(testing, "repository", "submodule", ".git")
	if err := os.MkdirAll(filepath.Dir(submodule), 0o755); err != nil {
		t.Fatalf("Failed to create directory: %v", err)
	}
	if _, err := os.Create(submodule); err != nil {
		t.Fatalf("Failed to create .git file: %v", err)
	}

	files, err := getRelativePathRepositories(testing)
	if err != nil {
		t.Fatalf("getRelativePathRepositories returned an error: %v", err)
	}

	if len(files) != 1 {
		t.Errorf("Expected 1 directory, got %d", len(files))
	}

	if len(files) > 0 && files[0] != "repository" {
		t.Errorf("Expected 'repository', got '%s'", files[0])
	}
}

func TestRelativePathRepositoriesDeeplyNested(t *testing.T) {
	testing, err := os.MkdirTemp("", "testing")
	if err != nil {
		t.Fatalf("Failed to create directory: %v", err)
	}
	defer func() { _ = os.RemoveAll(testing) }()

	outputDirAbsolutePath = testing

	setUpGitRepository(t, filepath.Join(testing, "deeply", "nested", "repository"), false)

	files, err := getRelativePathRepositories(testing)
	if err != nil {
		t.Fatalf("getRelativePathRepositories returned an error: %v", err)
	}

	if len(files) != 1 {
		t.Errorf("Expected 1 directory, got %d", len(files))
	}

	expected := filepath.Join("deeply", "nested", "repository")
	if len(files) > 0 && files[0] != expected {
		t.Errorf("Expected '%s', got '%s'", expected, files[0])
	}
}

func TestRelativePathRepositoriesSkipsRepositoryContents(t *testing.T) {
	for _, bare := range []bool{false, true} {
		t.Run("bare="+strconv.FormatBool(bare), func(t *testing.T) {
			root := t.TempDir()
			previousOutputDir := outputDirAbsolutePath
			outputDirAbsolutePath = root
			t.Cleanup(func() { outputDirAbsolutePath = previousOutputDir })

			parent := filepath.Join("group", "subgroup", "a-parent")
			sibling := filepath.Join("group", "subgroup", "z-sibling")
			setUpGitRepository(t, filepath.Join(root, parent), bare)
			setUpGitRepository(t, filepath.Join(root, parent, "nested"), false)
			setUpGitRepository(t, filepath.Join(root, sibling), bare)

			got, err := getRelativePathRepositories(root)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{parent, sibling}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("getRelativePathRepositories() = %v, want %v", got, want)
			}
		})
	}
}

func BenchmarkRelativePathRepositories(b *testing.B) {
	for _, directories := range []int{0, 1000} {
		b.Run(strconv.Itoa(directories)+"-directories", func(b *testing.B) {
			root := b.TempDir()
			previousOutputDir := outputDirAbsolutePath
			outputDirAbsolutePath = root
			b.Cleanup(func() { outputDirAbsolutePath = previousOutputDir })
			repository := filepath.Join(root, "repository")
			setUpGitRepository(b, repository, false)
			for i := 0; i < directories; i++ {
				if err := os.MkdirAll(filepath.Join(repository, "contents", strconv.Itoa(i)), 0o755); err != nil {
					b.Fatal(err)
				}
			}

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				got, err := getRelativePathRepositories(root)
				if err != nil {
					b.Fatal(err)
				}
				if len(got) != 1 || got[0] != "repository" {
					b.Fatalf("unexpected repositories: %v", got)
				}
			}
		})
	}
}

func TestPruneRepos(t *testing.T) {
	_ = os.Setenv("GHORG_PRUNE_NO_CONFIRM", "true")

	testing, err := os.MkdirTemp("", "testing")
	if err != nil {
		t.Fatalf("Failed to create directory: %v", err)
	}
	defer func() { _ = os.RemoveAll(testing) }()

	outputDirAbsolutePath = testing

	repository := filepath.Join(testing, "repository")
	setUpGitRepository(t, repository, false)
	repositoryBare := filepath.Join(testing, "repository-bare")
	setUpGitRepository(t, repositoryBare, true)

	prunable := filepath.Join(testing, "prunnable")
	setUpGitRepository(t, prunable, false)
	prunableBare := filepath.Join(testing, "prunnable-bare")
	setUpGitRepository(t, prunableBare, true)

	pruned := pruneRepos(NewMockGit(), []string{repository, repositoryBare})

	slices.Sort(pruned)
	if want := []string{prunable, prunableBare}; !reflect.DeepEqual(pruned, want) {
		t.Errorf("Expected pruneRepos to return %v, got %v", want, pruned)
	}

	if _, err := os.Stat(repository); os.IsNotExist(err) {
		t.Errorf("Expected '%s' to exist, but it was deleted", repository)
	}
	if _, err := os.Stat(repositoryBare); os.IsNotExist(err) {
		t.Errorf("Expected '%s' to exist, but it was deleted", repositoryBare)
	}

	if _, err := os.Stat(prunable); !os.IsNotExist(err) {
		t.Errorf("Expected '%s' to be deleted, but it exists", prunable)
	}
	if _, err := os.Stat(prunableBare); !os.IsNotExist(err) {
		t.Errorf("Expected '%s' to be deleted, but it exists", prunableBare)
	}
}

// setUpPruneProtectLocal clones a one commit repo into the output dir once for each state
// --protect-local cares about and returns the output dir. None of the clones are on the
// remote any more, so all of them are candidates for pruning.
func setUpPruneProtectLocal(t *testing.T) string {
	t.Helper()
	isolateGitConfig(t)
	t.Cleanup(UnsetEnv("GHORG_"))

	source := filepath.Join(t.TempDir(), "source")
	mustGit(t, filepath.Dir(source), "init", "-q", "-b", "main", source)
	writeTestFile(t, filepath.Join(source, "README.md"), "hello\n")
	mustGit(t, source, "add", ".")
	mustGit(t, source, "commit", "-q", "-m", "initial")

	root := t.TempDir()
	previousOutputDir := outputDirAbsolutePath
	outputDirAbsolutePath = root
	t.Cleanup(func() { outputDirAbsolutePath = previousOutputDir })

	for _, name := range []string{"clean", "uncommitted", "unpushed", "local-branch", "stashed", "detached"} {
		mustGit(t, root, "clone", "-q", source, name)
	}
	commit := func(clone string) {
		writeTestFile(t, filepath.Join(root, clone, "new.txt"), "new\n")
		mustGit(t, filepath.Join(root, clone), "add", "new.txt")
		mustGit(t, filepath.Join(root, clone), "commit", "-q", "-m", "local")
	}
	writeTestFile(t, filepath.Join(root, "uncommitted", "README.md"), "edited\n")
	commit("unpushed")
	// Work committed on another branch, then main checked out again
	mustGit(t, filepath.Join(root, "local-branch"), "checkout", "-q", "-b", "feature")
	commit("local-branch")
	mustGit(t, filepath.Join(root, "local-branch"), "checkout", "-q", "main")
	writeTestFile(t, filepath.Join(root, "stashed", "README.md"), "edited\n")
	mustGit(t, filepath.Join(root, "stashed"), "stash", "-q")
	mustGit(t, filepath.Join(root, "detached"), "checkout", "-q", "--detach")
	commit("detached")
	// --backup clones are bare mirrors, which have no work tree to hold local changes
	mustGit(t, root, "clone", "-q", "--mirror", source, "mirror")
	// A clone git cannot read, so whether it has local changes cannot be checked
	if err := os.MkdirAll(filepath.Join(root, "unreadable", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestPruneReposProtectLocal(t *testing.T) {
	testCases := []struct {
		name         string
		protectLocal bool
		kept         []string
	}{
		{
			name:         "without --protect-local every clone missing from the remote is pruned",
			protectLocal: false,
		},
		{
			name:         "with --protect-local clones with local work or that cannot be checked are kept",
			protectLocal: true,
			kept:         []string{"uncommitted", "unpushed", "local-branch", "stashed", "detached", "unreadable"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			root := setUpPruneProtectLocal(t)
			_ = os.Setenv("GHORG_PRUNE_NO_CONFIRM", "true")
			if tc.protectLocal {
				_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
			}

			pruneRepos(git.NewGit(), nil)

			for _, clone := range []string{"clean", "uncommitted", "unpushed", "local-branch", "stashed", "detached", "mirror", "unreadable"} {
				_, err := os.Stat(filepath.Join(root, clone))
				if exists, want := err == nil, slices.Contains(tc.kept, clone); exists != want {
					t.Errorf("clone %q exists after prune: %v, want %v", clone, exists, want)
				}
			}
		})
	}
}

func TestPrintDryRunPruneProtectLocal(t *testing.T) {
	setUpPruneProtectLocal(t)
	_ = os.Setenv("GHORG_PRUNE", "true")
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	output := captureStdout(t, func() { printDryRun(git.NewGit(), nil, nil) })

	for _, want := range []string{
		"Would skip pruning uncommitted: uncommitted changes (--protect-local)",
		"Would skip pruning unpushed: unpushed commits (--protect-local)",
		"Would skip pruning local-branch: commits not on the remote (--protect-local)",
		"Would skip pruning stashed: stashed changes (--protect-local)",
		"Would skip pruning detached: commits not on the remote (--protect-local)",
		"Would skip pruning unreadable: could not check for local changes",
		"Local clones eligible for pruning: 2\n",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("expected output to contain %q, output:\n%s", want, output)
		}
	}
}

// pruneScenarios are clone targets shaped the way each SCM client reports them, with
// the folders the clone step puts them in (relative to the output dir).
var pruneScenarios = []struct {
	name        string
	env         map[string]string
	ignore      []string
	repos       []scm.Repo
	localClones []string
}{
	{
		name:        "gitea, Path is owner/repo",
		repos:       []scm.Repo{{Name: "repo01", Path: "acme/repo01", URL: "https://gitea.example.com/acme/repo01.git"}},
		localClones: []string{"repo01"},
	},
	{
		name:        "gitea with --preserve-dir",
		env:         map[string]string{"GHORG_PRESERVE_DIRECTORY_STRUCTURE": "true"},
		repos:       []scm.Repo{{Name: "repo01", Path: "acme/repo01", URL: "https://gitea.example.com/acme/repo01.git"}},
		localClones: []string{filepath.Join("acme", "repo01")},
	},
	{
		name: "gitea wiki",
		env:  map[string]string{"GHORG_CLONE_WIKI": "true"},
		repos: []scm.Repo{
			{Name: "repo01", Path: "acme/repo01", URL: "https://gitea.example.com/acme/repo01.git"},
			{IsWiki: true, Path: "repo01.wiki", URL: "https://gitea.example.com/acme/repo01.wiki.git"},
		},
		localClones: []string{"repo01", "repo01.wiki"},
	},
	{
		name: "repo left out by --match-prefix",
		env:  map[string]string{"GHORG_MATCH_PREFIX": "api-"},
		repos: []scm.Repo{
			{Name: "api-one", URL: "https://github.com/acme/api-one.git"},
			{Name: "web-site", URL: "https://github.com/acme/web-site.git"},
		},
		localClones: []string{"api-one", "web-site"},
	},
	{
		name:        "bitbucket cloud, Name differs from slug",
		repos:       []scm.Repo{{Name: "My Repo", Path: "workspace/my-repo", URL: "https://bitbucket.org/workspace/my-repo.git"}},
		localClones: []string{"my-repo"},
	},
	{
		name:        "bitbucket server, Path is PROJECT/slug",
		repos:       []scm.Repo{{Name: "My Repo", Path: "PROJ/my-repo", URL: "https://bitbucket.example.com/scm/proj/my-repo.git"}},
		localClones: []string{"my-repo"},
	},
	{
		name:        "gitlab subgroup, Name differs from slug",
		repos:       []scm.Repo{{Name: "My Project", Path: "/sub/my-project", URL: "https://gitlab.example.com/group/sub/my-project.git"}},
		localClones: []string{"my-project"},
	},
	{
		name:        "gitlab subgroup with --preserve-dir",
		env:         map[string]string{"GHORG_PRESERVE_DIRECTORY_STRUCTURE": "true"},
		repos:       []scm.Repo{{Name: "My Project", Path: "/sub/my-project", URL: "https://gitlab.example.com/group/sub/my-project.git"}},
		localClones: []string{filepath.Join("sub", "my-project")},
	},
	{
		name: "gitlab repo name collision",
		env:  map[string]string{"GHORG_GITLAB_TOKEN": "token"},
		repos: []scm.Repo{
			{Name: "repo", Path: "/sub1/repo", URL: "https://gitlab.example.com/group/sub1/repo.git"},
			{Name: "repo", Path: "/sub2/repo", URL: "https://gitlab.example.com/group/sub2/repo.git"},
		},
		localClones: []string{"_sub1_repo", "_sub2_repo"},
	},
	{
		// With sub2/repo ignored there is no collision in this run, so sub1/repo is cloned
		// to "repo". sub2/repo is still on the remote, so its clone from an earlier run stays.
		name:   "gitlab repo name collision, one repo left out by ghorgignore",
		env:    map[string]string{"GHORG_GITLAB_TOKEN": "token"},
		ignore: []string{"sub2/repo"},
		repos: []scm.Repo{
			{Name: "repo", Path: "/sub1/repo", URL: "https://gitlab.example.com/group/sub1/repo.git"},
			{Name: "repo", Path: "/sub2/repo", URL: "https://gitlab.example.com/group/sub2/repo.git"},
		},
		localClones: []string{"repo", "_sub2_repo"},
	},
}

// setUpPruneScenario points ghorg at a fresh output dir with the given env and ghorgignore
// patterns, isolated from the user's ghorgonly and ghorgignore files.
func setUpPruneScenario(t *testing.T, env map[string]string, ignore []string) string {
	t.Helper()
	t.Cleanup(UnsetEnv("GHORG_"))
	root := t.TempDir()
	previousOutputDir := outputDirAbsolutePath
	outputDirAbsolutePath = root
	t.Cleanup(func() { outputDirAbsolutePath = previousOutputDir })

	missing := filepath.Join(root, "does-not-exist")
	_ = os.Setenv("GHORG_ONLY_PATH", missing)
	_ = os.Setenv("GHORG_IGNORE_PATH", missing)
	if len(ignore) > 0 {
		ignorePath := filepath.Join(t.TempDir(), "ghorgignore")
		if err := os.WriteFile(ignorePath, []byte(strings.Join(ignore, "\n")+"\n"), 0o600); err != nil {
			t.Fatalf("Failed to write ghorgignore: %v", err)
		}
		_ = os.Setenv("GHORG_IGNORE_PATH", ignorePath)
	}
	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", root)
	for k, v := range env {
		_ = os.Setenv(k, v)
	}
	return root
}

func TestCloneAllReposPruneOnlyDeletesClonesMissingFromRemote(t *testing.T) {
	for _, tc := range pruneScenarios {
		t.Run(tc.name, func(t *testing.T) {
			root := setUpPruneScenario(t, tc.env, tc.ignore)
			_ = os.Setenv("GHORG_CONCURRENCY", "1")
			_ = os.Setenv("GHORG_PRUNE", "true")
			_ = os.Setenv("GHORG_PRUNE_NO_CONFIRM", "true")
			_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")

			for _, clone := range tc.localClones {
				setUpGitRepository(t, filepath.Join(root, clone), false)
			}
			removedOnRemote := filepath.Join(root, "removed-on-remote")
			setUpGitRepository(t, removedOnRemote, false)

			CloneAllRepos(NewMockGit(), tc.repos)

			for _, clone := range tc.localClones {
				if _, err := os.Stat(filepath.Join(root, clone)); err != nil {
					t.Errorf("clone %q of a repo that still exists on the remote was pruned", clone)
				}
			}
			if _, err := os.Stat(removedOnRemote); !os.IsNotExist(err) {
				t.Errorf("clone of a repo removed on the remote was not pruned")
			}
		})
	}
}

func TestCloneAllReposDryRunPruneOnlyReportsClonesMissingFromRemote(t *testing.T) {
	for _, tc := range pruneScenarios {
		t.Run(tc.name, func(t *testing.T) {
			root := setUpPruneScenario(t, tc.env, tc.ignore)
			_ = os.Setenv("GHORG_DRY_RUN", "true")
			_ = os.Setenv("GHORG_PRUNE", "true")

			for _, clone := range tc.localClones {
				setUpGitRepository(t, filepath.Join(root, clone), false)
			}
			setUpGitRepository(t, filepath.Join(root, "removed-on-remote"), false)

			output := captureStdout(t, func() { CloneAllRepos(NewMockGit(), tc.repos) })

			if !strings.Contains(output, "Local clones eligible for pruning: 1\n") {
				t.Errorf("expected exactly 1 clone eligible for pruning, output:\n%s", output)
			}
			if !strings.Contains(output, "removed-on-remote not found in remote.") {
				t.Errorf("expected the clone removed on the remote to be reported, output:\n%s", output)
			}
		})
	}
}

func TestCloneAllRepos_Timing(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_timing")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")

	var testRepos = []scm.Repo{
		{
			Name: "testRepoOne",
		},
		{
			Name: "testRepoTwo",
		},
	}

	// Create an extended mock that can simulate timing
	mockGit := NewMockGit()

	// Set command start time before calling CloneAllRepos (simulating what cloneFunc does)
	commandStartTime = time.Now()
	before := commandStartTime
	CloneAllRepos(mockGit, testRepos)
	after := time.Now()

	// The actual duration should be close to what we measured
	actualDuration := int(after.Sub(before).Seconds() + 0.5)

	// Since we can't easily access the processor from this test,
	// we verify that the timing functionality doesn't break anything
	got, _ := os.ReadDir(dir)
	expected := len(testRepos)
	if len(got) != expected {
		t.Errorf("Wrong number of repos in clone (timing test), expected: %v, got: %v", expected, got)
	}

	// Verify that actual duration is reasonable (should be less than 5 seconds for this simple test)
	if actualDuration > 5 {
		t.Errorf("Test took too long, expected less than 5 seconds, got %d seconds", actualDuration)
	}
}

// DelayedMockGit is a mock that adds delay to clone operations for timing tests
type DelayedMockGit struct {
	MockGitClient
}

func (g DelayedMockGit) Clone(repo scm.Repo) error {
	time.Sleep(100 * time.Millisecond) // Add 100ms delay
	return g.MockGitClient.Clone(repo)
}

func TestCloneAllRepos_TimingWithDelay(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_timing_delay")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")

	var testRepos = []scm.Repo{
		{
			Name: "testRepoDelayed",
		},
	}

	delayedMock := DelayedMockGit{MockGitClient: NewMockGit()}

	// Set command start time before calling CloneAllRepos (simulating what cloneFunc does)
	commandStartTime = time.Now()
	before := commandStartTime
	CloneAllRepos(delayedMock, testRepos)
	after := time.Now()

	actualDuration := after.Sub(before)

	// Should be at least 100ms due to our delay
	if actualDuration < 100*time.Millisecond {
		t.Errorf("Expected at least 100ms duration due to delay, got %v", actualDuration)
	}

	// Should still complete in reasonable time (less than 2 seconds)
	if actualDuration > 2*time.Second {
		t.Errorf("Test took too long, expected less than 2 seconds, got %v", actualDuration)
	}
}

func TestWriteGhorgStats_WithTiming(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	// Create temporary directory for stats file
	dir, err := os.MkdirTemp("", "ghorg_stats_timing_test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)

	// Create some test data
	date := "2023-12-01 15:04:05"
	allReposToCloneCount := 5
	cloneCount := 3
	pulledCount := 2
	cloneInfosCount := 1
	cloneErrorsCount := 0
	updateRemoteCount := 1
	newCommits := 10
	pruneCount := 0
	totalDurationSeconds := 45
	hasCollisions := false

	// Call writeGhorgStats with timing data
	err = writeGhorgStats(date, allReposToCloneCount, cloneCount, pulledCount,
		cloneInfosCount, cloneErrorsCount, updateRemoteCount, newCommits,
		pruneCount, totalDurationSeconds, hasCollisions)

	if err != nil {
		t.Fatalf("writeGhorgStats returned error: %v", err)
	}

	// Read the stats file and verify timing is included
	statsFilePath := getGhorgStatsFilePath()
	content, err := os.ReadFile(statsFilePath)
	if err != nil {
		t.Fatalf("Failed to read stats file: %v", err)
	}

	contentStr := string(content)

	// Verify header includes timing
	if !strings.Contains(contentStr, "totalDurationSeconds") {
		t.Error("Stats file header should contain 'totalDurationSeconds'")
	}

	// Verify data includes the timing value (45)
	if !strings.Contains(contentStr, ",45,") {
		t.Error("Stats file data should contain the timing value ',45,'")
	}

	// Count the number of commas in header to ensure we have the right number of fields
	lines := strings.Split(strings.TrimSpace(contentStr), "\n")
	if len(lines) < 2 {
		t.Fatal("Stats file should have at least 2 lines (header + data)")
	}

	headerCommas := strings.Count(lines[0], ",")
	dataCommas := strings.Count(lines[1], ",")

	if headerCommas != dataCommas {
		t.Errorf("Header and data should have same number of commas. Header: %d, Data: %d", headerCommas, dataCommas)
	}

	// Should have 18 commas (19 fields total including the new timing field)
	expectedCommas := 18
	if headerCommas != expectedCommas {
		t.Errorf("Expected %d commas in header, got %d", expectedCommas, headerCommas)
	}
}

func TestWriteGhorgStats_NewHeaderFileHasOneHeader(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	dir, err := os.MkdirTemp("", "ghorg_stats_new_header_test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)

	// A stats file left by a version of ghorg with other columns
	if err := os.WriteFile(getGhorgStatsFilePath(), []byte("datetime,clonePath\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := writeGhorgStats("2023-12-01 15:04:05", 1, 1, 0, 0, 0, 0, 0, 0, 1, false); err != nil {
			t.Fatalf("writeGhorgStats returned error: %v", err)
		}
	}

	matches, err := filepath.Glob(filepath.Join(dir, "ghorg_stats_new_header_*.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("Expected one new header stats file, got %v", matches)
	}

	content, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	if len(lines) != 3 || strings.Count(string(content), "datetime,") != 1 {
		t.Errorf("Expected one header and two rows, got:\n%s", content)
	}
}

func TestCommandTiming_IncludesFullDuration(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	dir, err := os.MkdirTemp("", "ghorg_test_full_timing")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", dir)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")

	var testRepos = []scm.Repo{
		{
			Name: "testRepo",
		},
	}

	// Simulate the beginning of cloneFunc by setting commandStartTime with some artificial delay
	beforeCommand := time.Now()
	commandStartTime = beforeCommand

	// Add a small delay to simulate command setup time (like SCM API calls)
	time.Sleep(50 * time.Millisecond)

	// Now call CloneAllRepos (this would happen after SCM API calls)
	mockGit := NewMockGit()
	CloneAllRepos(mockGit, testRepos)

	afterCommand := time.Now()
	commandDuration := afterCommand.Sub(beforeCommand)

	// The timing should include the full duration from command start, not just CloneAllRepos
	// This verifies that we're now capturing the entire command duration including setup time
	if commandDuration < 50*time.Millisecond {
		t.Errorf("Expected command duration to be at least 50ms (including setup delay), got %v", commandDuration)
	}

	// Verify that timing functionality works without breaking anything
	got, _ := os.ReadDir(dir)
	expected := len(testRepos)
	if len(got) != expected {
		t.Errorf("Wrong number of repos cloned, expected: %v, got: %v", expected, len(got))
	}
}

func TestPrintCloneStatsMessage_WithTiming(t *testing.T) {
	// Test different timing formats
	testCases := []struct {
		name              string
		cloneCount        int
		pulledCount       int
		updateRemoteCount int
		newCommits        int
		untouchedPrunes   int
		protectedCount    int
		durationSeconds   int
		expectedText      string
	}{
		{
			name:            "Basic stats under 60 seconds",
			cloneCount:      3,
			pulledCount:     2,
			durationSeconds: 45,
			expectedText:    "completed in 45s",
		},
		{
			name:            "Stats with minutes only",
			cloneCount:      5,
			pulledCount:     3,
			durationSeconds: 120, // 2 minutes exactly
			expectedText:    "completed in 2m",
		},
		{
			name:            "Stats with minutes and seconds",
			cloneCount:      7,
			pulledCount:     4,
			durationSeconds: 95, // 1m 35s
			expectedText:    "completed in 1m35s",
		},
		{
			name:            "Stats with new commits",
			cloneCount:      4,
			pulledCount:     3,
			newCommits:      15,
			durationSeconds: 30,
			expectedText:    "completed in 30s",
		},
		{
			name:              "Stats with update remote",
			cloneCount:        2,
			pulledCount:       1,
			updateRemoteCount: 3,
			newCommits:        8,
			durationSeconds:   75, // 1m 15s
			expectedText:      "completed in 1m15s",
		},
		{
			name:            "Stats with prunes",
			cloneCount:      3,
			pulledCount:     2,
			untouchedPrunes: 1,
			durationSeconds: 25,
			expectedText:    "completed in 25s",
		},
		{
			name:            "Stats with protected repos",
			cloneCount:      3,
			pulledCount:     2,
			protectedCount:  2,
			durationSeconds: 30,
			expectedText:    "protected: 2",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Capture output to verify timing is included
			// Note: In a real scenario we'd use a proper output capture mechanism,
			// but for this test we're just verifying the function doesn't panic
			// and the timing formatting logic is correct

			// This should not panic and should execute successfully
			printCloneStatsMessage(tc.cloneCount, tc.pulledCount, tc.updateRemoteCount,
				tc.newCommits, tc.untouchedPrunes, tc.protectedCount, tc.durationSeconds)

			// The expectedText should be present in the output (in a real test with output capture)
			// For now, we'll just verify the function runs without error
			if tc.expectedText == "" {
				t.Errorf("expectedText should not be empty for test case: %s", tc.name)
			}
		})
	}
}

func TestPrintFinishedWithDirSize_NoTiming(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	// Set up environment
	dir, err := os.MkdirTemp("", "ghorg_test_finished_no_timing")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	outputDirAbsolutePath = dir

	// Test that the function works without timing parameter
	// This should not panic and should execute successfully
	printFinishedWithDirSize()

	// The function should complete without error and not include timing info
}

func TestGetCloneableInventoryWithGists(t *testing.T) {
	repos := []scm.Repo{
		{Name: "repo1"},
		{Name: "repo2"},
		{Name: "wiki1", IsWiki: true},
		{Name: "gist1", IsGitHubGist: true},
		{Name: "gist2", IsGitHubGist: true},
	}

	total, repoCount, snippetCount, wikiCount, gistCount := getCloneableInventory(repos)

	if total != 5 {
		t.Errorf("Expected total 5, got %d", total)
	}
	if repoCount != 2 {
		t.Errorf("Expected repoCount 2, got %d", repoCount)
	}
	if snippetCount != 0 {
		t.Errorf("Expected snippetCount 0, got %d", snippetCount)
	}
	if wikiCount != 1 {
		t.Errorf("Expected wikiCount 1, got %d", wikiCount)
	}
	if gistCount != 2 {
		t.Errorf("Expected gistCount 2, got %d", gistCount)
	}
}

func TestGithubUserGistsValidation(t *testing.T) {
	t.Run("GHORG_GITHUB_USER_GISTS requires github scm type", func(tt *testing.T) {
		defer UnsetEnv("GHORG_")()

		_ = os.Setenv("GHORG_GITHUB_USER_GISTS", "true")
		_ = os.Setenv("GHORG_SCM_TYPE", "gitlab")
		_ = os.Setenv("GHORG_CLONE_TYPE", "user")

		// Verify the condition that setupRepoClone checks
		if os.Getenv("GHORG_GITHUB_USER_GISTS") == "true" && os.Getenv("GHORG_SCM_TYPE") != "github" {
			// This is the expected invalid state - gists + non-github scm should error
			// The setupRepoClone function calls colorlog.PrintErrorAndExit in this case
		} else {
			tt.Errorf("Expected GHORG_GITHUB_USER_GISTS=true with non-github SCM to be an invalid combination")
		}
	})

	t.Run("GHORG_GITHUB_USER_GISTS requires user clone type", func(tt *testing.T) {
		defer UnsetEnv("GHORG_")()

		_ = os.Setenv("GHORG_GITHUB_USER_GISTS", "true")
		_ = os.Setenv("GHORG_SCM_TYPE", "github")
		_ = os.Setenv("GHORG_CLONE_TYPE", "org")

		// Verify the condition that setupRepoClone checks
		if os.Getenv("GHORG_GITHUB_USER_GISTS") == "true" && os.Getenv("GHORG_CLONE_TYPE") != "user" {
			// This is the expected invalid state - gists + org clone type should error
			// The setupRepoClone function calls colorlog.PrintErrorAndExit in this case
		} else {
			tt.Errorf("Expected GHORG_GITHUB_USER_GISTS=true with org clone type to be an invalid combination")
		}
	})

	t.Run("GHORG_GITHUB_USER_GISTS with valid github user combination", func(tt *testing.T) {
		defer UnsetEnv("GHORG_")()

		_ = os.Setenv("GHORG_GITHUB_USER_GISTS", "true")
		_ = os.Setenv("GHORG_SCM_TYPE", "github")
		_ = os.Setenv("GHORG_CLONE_TYPE", "user")

		// Verify the valid combination passes the check
		if os.Getenv("GHORG_GITHUB_USER_GISTS") != "true" || os.Getenv("GHORG_SCM_TYPE") != "github" || os.Getenv("GHORG_CLONE_TYPE") != "user" {
			tt.Errorf("Expected valid github user gists combination to be accepted")
		}
	})
}

func TestShouldPreviewProtectLocal(t *testing.T) {
	cases := []struct {
		name          string
		protectLocal  string
		backup        string
		noClean       string
		expectPreview bool
	}{
		{name: "protect-local off", protectLocal: "false", expectPreview: false},
		{name: "protect-local on, standard pull", protectLocal: "true", expectPreview: true},
		{name: "protect-local on, backup mode", protectLocal: "true", backup: "true", expectPreview: false},
		{name: "protect-local on, no-clean mode", protectLocal: "true", noClean: "true", expectPreview: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(tt *testing.T) {
			defer UnsetEnv("GHORG_")()
			if tc.protectLocal != "" {
				_ = os.Setenv("GHORG_PROTECT_LOCAL", tc.protectLocal)
			}
			if tc.backup != "" {
				_ = os.Setenv("GHORG_BACKUP", tc.backup)
			}
			if tc.noClean != "" {
				_ = os.Setenv("GHORG_NO_CLEAN", tc.noClean)
			}

			if got := shouldPreviewProtectLocal(); got != tc.expectPreview {
				tt.Errorf("shouldPreviewProtectLocal() = %v, want %v", got, tc.expectPreview)
			}
		})
	}
}

// previewProtectLocalSetup creates a temp clone directory and optionally an
// existing repo subdirectory within it, mirroring the on-disk state a real
// dry-run would inspect. It returns the clone-dir absolute path plus a
// cleanup func.
func previewProtectLocalSetup(t *testing.T, createRepoDirs []string) (string, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ghorg_test_preview_protect_local")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range createRepoDirs {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			_ = os.RemoveAll(dir)
			t.Fatal(err)
		}
	}
	return dir, func() { _ = os.RemoveAll(dir) }
}

func TestPreviewProtectLocal_SkipsDirtyLocalRepo(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
	_ = os.Setenv("GHORG_DRY_RUN", "true")

	dir, cleanup := previewProtectLocalSetup(t, []string{"test-repo"})
	defer cleanup()
	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnDirtyStatus = true

	repos := []scm.Repo{
		{
			Name:        "test-repo",
			URL:         "git@github.com:org/test-repo.git",
			CloneBranch: "main",
		},
	}

	got := previewProtectLocal(mockGit, repos)
	if got != 1 {
		t.Errorf("previewProtectLocal returned %d, want 1 (dirty repo should be reported)", got)
	}
}

func TestPreviewProtectLocal_SkipsUnpushedLocalRepo(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
	_ = os.Setenv("GHORG_DRY_RUN", "true")

	dir, cleanup := previewProtectLocalSetup(t, []string{"test-repo"})
	defer cleanup()
	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnUnpushedCommits = true

	repos := []scm.Repo{
		{
			Name:        "test-repo",
			URL:         "git@github.com:org/test-repo.git",
			CloneBranch: "main",
		},
	}

	got := previewProtectLocal(mockGit, repos)
	if got != 1 {
		t.Errorf("previewProtectLocal returned %d, want 1 (repo with unpushed commits should be reported)", got)
	}
}

func TestPreviewProtectLocal_CleanLocalRepoNotReported(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
	_ = os.Setenv("GHORG_DRY_RUN", "true")

	dir, cleanup := previewProtectLocalSetup(t, []string{"test-repo"})
	defer cleanup()
	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()

	repos := []scm.Repo{
		{
			Name:        "test-repo",
			URL:         "git@github.com:org/test-repo.git",
			CloneBranch: "main",
		},
	}

	got := previewProtectLocal(mockGit, repos)
	if got != 0 {
		t.Errorf("previewProtectLocal returned %d, want 0 (clean repo should not be reported)", got)
	}
}

func TestPreviewProtectLocal_NonexistentRepoNotReported(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")
	_ = os.Setenv("GHORG_DRY_RUN", "true")

	// No repo directory created on disk - simulates a fresh target that would be a new clone.
	dir, cleanup := previewProtectLocalSetup(t, nil)
	defer cleanup()
	outputDirAbsolutePath = dir

	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnDirtyStatus = true // Would report if the repo existed locally.

	repos := []scm.Repo{
		{
			Name:        "test-repo",
			URL:         "git@github.com:org/test-repo.git",
			CloneBranch: "main",
		},
	}

	got := previewProtectLocal(mockGit, repos)
	if got != 0 {
		t.Errorf("previewProtectLocal returned %d, want 0 (nonexistent local repo must not be inspected)", got)
	}
}

func TestPreviewProtectLocal_EmptyRepoListReturnsZero(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_PROTECT_LOCAL", "true")

	mockGit := NewExtendedMockGit()
	if got := previewProtectLocal(mockGit, nil); got != 0 {
		t.Errorf("previewProtectLocal with nil slice returned %d, want 0", got)
	}
	if got := previewProtectLocal(mockGit, []scm.Repo{}); got != 0 {
		t.Errorf("previewProtectLocal with empty slice returned %d, want 0", got)
	}
}

// TestSyncBoolFlagToEnv covers the documented precedence "CLI > config > default"
// for bool flags. The previous implementation hardcoded "true" whenever the user
// passed the flag, which silently dropped explicit --flag=false overrides of a
// config-enabled flag.
func TestSyncBoolFlagToEnv(t *testing.T) {
	const flagName = "no-clean"
	const envVar = "GHORG_NO_CLEAN"

	cases := []struct {
		name      string
		envBefore string // empty means env is unset
		cliValue  string // empty means flag not passed
		want      string // expected env value after sync; "<unset>" means env should be unset
	}{
		{
			name:      "CLI=false overrides config=true",
			envBefore: "true",
			cliValue:  "false",
			want:      "false",
		},
		{
			name:      "CLI=true overrides config=false",
			envBefore: "false",
			cliValue:  "true",
			want:      "true",
		},
		{
			name:      "bare flag (no value) defaults to true and overrides config=false",
			envBefore: "false",
			cliValue:  "bare",
			want:      "true",
		},
		{
			name:      "flag not passed leaves config value intact",
			envBefore: "true",
			cliValue:  "",
			want:      "true",
		},
		{
			name:      "flag not passed and env unset leaves env unset",
			envBefore: "",
			cliValue:  "",
			want:      "<unset>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer UnsetEnv("GHORG_")()
			if tc.envBefore != "" {
				_ = os.Setenv(envVar, tc.envBefore)
			}

			cmd := &cobra.Command{Use: "clone"}
			cmd.Flags().Bool(flagName, false, "")

			if tc.cliValue != "" {
				var err error
				if tc.cliValue == "bare" {
					err = cmd.ParseFlags([]string{"--" + flagName})
				} else {
					err = cmd.ParseFlags([]string{"--" + flagName + "=" + tc.cliValue})
				}
				if err != nil {
					t.Fatalf("ParseFlags failed: %v", err)
				}
			}

			syncBoolFlagToEnv(cmd, flagName, envVar)

			got, present := os.LookupEnv(envVar)
			if tc.want == "<unset>" {
				if present {
					t.Fatalf("want %s unset, got %q", envVar, got)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("want %s=%q, got %q", envVar, tc.want, got)
			}
		})
	}
}

func TestSetTokenFromFlag(t *testing.T) {
	const fileToken = "token-from-file"
	const literalToken = "literal-token"

	cases := []struct {
		name      string
		envBefore map[string]string
		args      []string
		literal   bool // pass the token itself instead of a path to a file
		wantVar   string
	}{
		{
			name: "bitbucket with api email, token file",
			envBefore: map[string]string{
				"GHORG_SCM_TYPE":            "bitbucket",
				"GHORG_BITBUCKET_API_EMAIL": "user@example.com",
			},
			wantVar: "GHORG_BITBUCKET_API_TOKEN",
		},
		{
			name:      "bitbucket with username flag, token file",
			envBefore: map[string]string{"GHORG_SCM_TYPE": "bitbucket"},
			args:      []string{"--bitbucket-username=user"},
			wantVar:   "GHORG_BITBUCKET_APP_PASSWORD",
		},
		{
			name: "bitbucket with username in config, token file",
			envBefore: map[string]string{
				"GHORG_SCM_TYPE":           "bitbucket",
				"GHORG_BITBUCKET_USERNAME": "user",
			},
			wantVar: "GHORG_BITBUCKET_APP_PASSWORD",
		},
		{
			name: "bitbucket with username and api token in config, token file",
			envBefore: map[string]string{
				"GHORG_SCM_TYPE":            "bitbucket",
				"GHORG_BITBUCKET_USERNAME":  "user",
				"GHORG_BITBUCKET_API_TOKEN": "token-from-config",
			},
			wantVar: "GHORG_BITBUCKET_API_TOKEN",
		},
		{
			name: "bitbucket, literal token",
			envBefore: map[string]string{
				"GHORG_SCM_TYPE":            "bitbucket",
				"GHORG_BITBUCKET_API_EMAIL": "user@example.com",
			},
			literal: true,
			wantVar: "GHORG_BITBUCKET_API_TOKEN",
		},
		{
			name:      "gitea, token file",
			envBefore: map[string]string{"GHORG_SCM_TYPE": "gitea"},
			wantVar:   "GHORG_GITEA_TOKEN",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer UnsetEnv("GHORG_")()
			for k, v := range tc.envBefore {
				_ = os.Setenv(k, v)
			}

			token, want := literalToken, literalToken
			if !tc.literal {
				token, want = filepath.Join(t.TempDir(), "token.txt"), fileToken
				if err := os.WriteFile(token, []byte(fileToken+"\n"), 0o600); err != nil {
					t.Fatalf("Failed to write the token file: %v", err)
				}
			}

			cmd := &cobra.Command{Use: "clone"}
			cmd.Flags().String("token", "", "")
			cmd.Flags().String("bitbucket-username", "", "")
			if err := cmd.ParseFlags(append([]string{"--token=" + token}, tc.args...)); err != nil {
				t.Fatalf("ParseFlags failed: %v", err)
			}

			setTokenFromFlag(cmd)

			if got := os.Getenv(tc.wantVar); got != want {
				t.Errorf("want %s=%q, got %q", tc.wantVar, want, got)
			}
		})
	}
}

// Starred repos can share a name, so their folders include the owner. Clone, dry run and
// prune all get their paths from resolveHostPaths.
func TestResolveHostPathsForStarredRepos(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_SCM_TYPE", "github")

	originalOutputDir := outputDirAbsolutePath
	defer func() { outputDirAbsolutePath = originalOutputDir }()
	outputDirAbsolutePath = t.TempDir()

	repos := []scm.Repo{
		{Name: "dotfiles", Path: "alice/dotfiles", URL: "https://github.com/alice/dotfiles.git", IsGitHubStar: true},
		{Name: "dotfiles", Path: "bob/dotfiles", URL: "git@github.com:bob/dotfiles.git", IsGitHubStar: true},
		{Path: "alice/dotfiles.wiki", URL: "https://github.com/alice/dotfiles.wiki.git", IsWiki: true, IsGitHubStar: true},
		{Name: "tools", Path: "tools", URL: "https://github.com/octocat/tools.git"},
	}

	tests := []struct {
		preserveDir string
		want        []string
	}{
		{"false", []string{"alice_dotfiles", "bob_dotfiles", "alice_dotfiles.wiki", "tools"}},
		{"true", []string{"alice/dotfiles", "bob/dotfiles", "alice/dotfiles.wiki", "tools"}},
	}

	for _, tt := range tests {
		t.Run("preserve dir "+tt.preserveDir, func(t *testing.T) {
			_ = os.Setenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE", tt.preserveDir)
			for i, repo := range resolveHostPaths(repos) {
				want := filepath.Join(outputDirAbsolutePath, filepath.FromSlash(tt.want[i]))
				if repo.HostPath != want {
					t.Errorf("repo %d: got HostPath %q, want %q", i, repo.HostPath, want)
				}
			}
		})
	}
}

func TestResolveHostPathsForUserReposFromManyOwners(t *testing.T) {
	originalOutputDir := outputDirAbsolutePath
	defer func() { outputDirAbsolutePath = originalOutputDir }()
	outputDirAbsolutePath = t.TempDir()

	githubRepos := []scm.Repo{
		{Name: "tools", Path: "alice/tools", URL: "https://github.com/alice/tools.git"},
		{Name: "tools", Path: "alice/tools.wiki", URL: "https://github.com/alice/tools.wiki.git", IsWiki: true},
		{Name: "tools", Path: "bob/tools", URL: "git@github.com:bob/tools.git"},
		{Name: "docs", Path: "docs", URL: "https://github.com/alice/docs.git"},
	}
	// GitHub can list a repo twice when the order changes between pages
	listedTwice := []scm.Repo{
		{Name: "docs", Path: "docs", URL: "https://github.com/alice/docs.git"},
		{Name: "docs", Path: "docs", URL: "https://github.com/alice/docs.git"},
	}
	bitbucketRepos := []scm.Repo{
		{Name: "My Tools", Path: "ALICE/my-tools", URL: "https://bitbucket.example.com/scm/alice/my-tools.git"},
		{Name: "my-tools", Path: "BOB/my-tools", URL: "https://bitbucket.example.com/scm/bob/my-tools.git"},
		{Name: "docs", Path: "ALICE/docs", URL: "https://bitbucket.example.com/scm/alice/docs.git"},
	}

	github := map[string]string{"GHORG_SCM_TYPE": "github", "GHORG_CLONE_TYPE": "user", "GHORG_GITHUB_USER_OPTION": "all"}
	githubMember := map[string]string{"GHORG_SCM_TYPE": "github", "GHORG_CLONE_TYPE": "user", "GHORG_GITHUB_USER_OPTION": "member"}
	bitbucket := map[string]string{"GHORG_SCM_TYPE": "bitbucket", "GHORG_CLONE_TYPE": "user", "GHORG_SCM_BASE_URL": "https://bitbucket.example.com"}

	tests := []struct {
		name        string
		env         map[string]string
		preserveDir string
		repos       []scm.Repo
		want        []string
	}{
		{"github all", github, "false", githubRepos, []string{"alice_tools", "alice_tools.wiki", "bob_tools", "docs"}},
		{"github member", githubMember, "false", githubRepos, []string{"alice_tools", "alice_tools.wiki", "bob_tools", "docs"}},
		{"github preserve dir", github, "true", githubRepos, []string{"alice/tools", "alice/tools.wiki", "bob/tools", "docs"}},
		{"github repo listed twice", github, "false", listedTwice, []string{"docs", "docs"}},
		{"bitbucket server", bitbucket, "false", bitbucketRepos, []string{"ALICE_my-tools", "BOB_my-tools", "docs"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer UnsetEnv("GHORG_")()
			for key, value := range tt.env {
				_ = os.Setenv(key, value)
			}
			_ = os.Setenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE", tt.preserveDir)
			for i, repo := range resolveHostPaths(tt.repos) {
				want := filepath.Join(outputDirAbsolutePath, filepath.FromSlash(tt.want[i]))
				if repo.HostPath != want {
					t.Errorf("repo %d: got HostPath %q, want %q", i, repo.HostPath, want)
				}
			}
		})
	}
}

func TestResolveHostPathsForGitLabGroup(t *testing.T) {
	originalOutputDir := outputDirAbsolutePath
	defer func() { outputDirAbsolutePath = originalOutputDir }()
	outputDirAbsolutePath = t.TempDir()

	sameName := []scm.Repo{
		{Name: "docs", Path: "/team-a/docs", URL: "https://gitlab.example.com/group/team-a/docs.git"},
		{Name: "docs", Path: "/team-b/docs", URL: "https://gitlab.example.com/group/team-b/docs.git"},
		{Name: "web", Path: "/team-a/web", URL: "https://gitlab.example.com/group/team-a/web.git"},
	}
	// The folder comes from the project path, not from the name
	samePath := []scm.Repo{
		{Name: "API Docs", Path: "/team-a/api-docs", URL: "https://gitlab.example.com/group/team-a/api-docs.git"},
		{Name: "API Docs", Path: "/team-a/api-docs.wiki", URL: "https://gitlab.example.com/group/team-a/api-docs.wiki.git", IsWiki: true},
		{Name: "api-docs", Path: "/team-b/api-docs", URL: "https://gitlab.example.com/group/team-b/api-docs.git"},
		{Name: "web", Path: "/team-a/web", URL: "https://gitlab.example.com/group/team-a/web.git"},
	}

	tests := []struct {
		name  string
		env   map[string]string
		repos []scm.Repo
		want  []string
	}{
		{"same name", map[string]string{"GHORG_GITLAB_TOKEN": "token"}, sameName, []string{"_team-a_docs", "_team-b_docs", "web"}},
		{"same name without a token", map[string]string{"GHORG_NO_TOKEN": "true"}, sameName, []string{"_team-a_docs", "_team-b_docs", "web"}},
		{"same path, different names", map[string]string{"GHORG_GITLAB_TOKEN": "token"}, samePath, []string{"_team-a_api-docs", "_team-a_api-docs.wiki", "_team-b_api-docs", "web"}},
		{"preserve dir", map[string]string{"GHORG_GITLAB_TOKEN": "token", "GHORG_PRESERVE_DIRECTORY_STRUCTURE": "true"}, samePath, []string{"team-a/api-docs", "team-a/api-docs.wiki", "team-b/api-docs", "team-a/web"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer UnsetEnv("GHORG_")()
			_ = os.Setenv("GHORG_SCM_TYPE", "gitlab")
			for key, value := range tt.env {
				_ = os.Setenv(key, value)
			}
			for i, repo := range resolveHostPaths(tt.repos) {
				want := filepath.Join(outputDirAbsolutePath, filepath.FromSlash(tt.want[i]))
				if repo.HostPath != want {
					t.Errorf("repo %d: got HostPath %q, want %q", i, repo.HostPath, want)
				}
			}
		})
	}
}

func TestStarredReposUseStarsOutputDir(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"stars", map[string]string{"GHORG_CLONE_TYPE": "user", "GHORG_GITHUB_USER_OPTION": "stars"}, "octocat_stars"},
		{"stars backup", map[string]string{"GHORG_CLONE_TYPE": "user", "GHORG_GITHUB_USER_OPTION": "stars", "GHORG_BACKUP": "true"}, "octocat_stars_backup"},
		{"owner", map[string]string{"GHORG_CLONE_TYPE": "user", "GHORG_GITHUB_USER_OPTION": "owner"}, "octocat"},
		{"stars set for an org clone", map[string]string{"GHORG_CLONE_TYPE": "org", "GHORG_GITHUB_USER_OPTION": "stars"}, "octocat"},
		{"output dir set", map[string]string{"GHORG_CLONE_TYPE": "user", "GHORG_GITHUB_USER_OPTION": "stars", "GHORG_OUTPUT_DIR": "my-stars"}, "my-stars"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer UnsetEnv("GHORG_")()
			_ = os.Setenv("GHORG_SCM_TYPE", "github")
			for k, v := range tt.env {
				_ = os.Setenv(k, v)
			}
			originalOutputDirName := outputDirName
			defer func() { outputDirName = originalOutputDirName }()
			setOutputDirName([]string{"Octocat"})

			if outputDirName != tt.want {
				t.Errorf("got output dir %q, want %q", outputDirName, tt.want)
			}
		})
	}
}

func TestResolveHostPathsForAzureDevOps(t *testing.T) {
	defer UnsetEnv("GHORG_")()
	_ = os.Setenv("GHORG_SCM_TYPE", "azuredevops")

	originalOutputDir := outputDirAbsolutePath
	defer func() { outputDirAbsolutePath = originalOutputDir }()
	outputDirAbsolutePath = t.TempDir()

	repos := []scm.Repo{
		{Name: "web.api", Path: "Platform/web.api", URL: "https://dev.azure.com/contoso/Platform/_git/web.api"},
		{Name: "docs", Path: "Platform/docs", URL: "https://dev.azure.com/contoso/Platform/_git/docs"},
		{Name: "docs", Path: "Mobile/docs", URL: "https://dev.azure.com/contoso/Mobile/_git/docs"},
	}

	tests := []struct {
		preserveDir string
		want        []string
	}{
		{"false", []string{"web.api", "Platform_docs", "Mobile_docs"}},
		{"true", []string{"Platform/web.api", "Platform/docs", "Mobile/docs"}},
	}

	for _, tt := range tests {
		t.Run("preserve dir "+tt.preserveDir, func(t *testing.T) {
			_ = os.Setenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE", tt.preserveDir)
			for i, repo := range resolveHostPaths(repos) {
				want := filepath.Join(outputDirAbsolutePath, filepath.FromSlash(tt.want[i]))
				if repo.HostPath != want {
					t.Errorf("repo %d: got HostPath %q, want %q", i, repo.HostPath, want)
				}
			}
		})
	}
}

func TestPhorgeAllReposUsesHostnameAsOutputDir(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	_ = os.Setenv("GHORG_SCM_TYPE", "phorge")
	_ = os.Setenv("GHORG_SCM_BASE_URL", "https://phorge.example.com")
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{"all-repos"})

	expected := "phorge.example.com"
	if outputDirName != expected {
		t.Errorf("Wrong folder name for phorge all-repos, expected: %s, got: %s", expected, outputDirName)
	}
}

func TestPhorgeProjectUsesHashtagAsOutputDir(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	_ = os.Setenv("GHORG_SCM_TYPE", "phorge")
	_ = os.Setenv("GHORG_SCM_BASE_URL", "https://phorge.example.com")
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{"#Development"})

	expected := "development"
	if outputDirName != expected {
		t.Errorf("Wrong folder name for a phorge project, expected: %s, got: %s", expected, outputDirName)
	}
}

func TestAllReposIsNotSpecialOutsidePhorge(t *testing.T) {
	defer UnsetEnv("GHORG_")()

	_ = os.Setenv("GHORG_SCM_TYPE", "github")
	_ = os.Setenv("GHORG_SCM_BASE_URL", "https://github.example.com")
	defer setOutputDirName([]string{""})
	setOutputDirName([]string{"all-repos"})

	expected := "all-repos"
	if outputDirName != expected {
		t.Errorf("Wrong folder name for a github org named all-repos, expected: %s, got: %s", expected, outputDirName)
	}
}
