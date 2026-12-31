package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gabrie30/ghorg/git"
	"github.com/gabrie30/ghorg/scm"
)

// setUpReportTest points the output directory at a temporary directory and returns it
func setUpReportTest(t *testing.T) string {
	t.Helper()
	t.Cleanup(UnsetEnv("GHORG_"))
	dir := t.TempDir()
	previousOutputDir := outputDirAbsolutePath
	outputDirAbsolutePath = dir
	t.Cleanup(func() { outputDirAbsolutePath = previousOutputDir })
	return dir
}

// processOne runs one repo through a new processor and returns the result it recorded
func processOne(t *testing.T, gitter git.Gitter, repo scm.Repo) (RepoResult, CloneStats) {
	t.Helper()
	processor := NewRepositoryProcessor(gitter)
	processor.ProcessRepository(&repo, map[string]bool{}, false, repo.Name, 0)
	results := processor.GetResults()
	if len(results) != 1 {
		t.Fatalf("Expected 1 result, got %d: %+v", len(results), results)
	}
	return results[0], processor.GetStats()
}

func testRepo() scm.Repo {
	return scm.Repo{Name: "test-repo", URL: "https://github.com/org/test-repo", CloneBranch: "main"}
}

// existingClone creates the folder of a clone that is already on disk
func existingClone(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "test-repo"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryProcessor_ResultForNewClone(t *testing.T) {
	dir := setUpReportTest(t)

	got, _ := processOne(t, NewExtendedMockGit(), testRepo())

	if got.Name != "test-repo" || got.Type != "repo" || got.URL != "https://github.com/org/test-repo" ||
		got.Path != filepath.Join(dir, "test-repo") || got.Branch != "main" {
		t.Errorf("Unexpected repo fields: %+v", got)
	}
	if got.Action != reportActionClone || got.Status != reportStatusSuccess {
		t.Errorf("Expected action %q status %q, got %q %q", reportActionClone, reportStatusSuccess, got.Action, got.Status)
	}
	if len(got.Errors) != 0 || len(got.Infos) != 0 {
		t.Errorf("Expected no messages, got errors %v infos %v", got.Errors, got.Infos)
	}
}

func TestRepositoryProcessor_ResultForFailedClone(t *testing.T) {
	setUpReportTest(t)
	mockGit := NewExtendedMockGit()
	mockGit.shouldFailClone = true

	got, _ := processOne(t, mockGit, testRepo())

	if got.Action != reportActionClone || got.Status != reportStatusFailed {
		t.Errorf("Expected action %q status %q, got %q %q", reportActionClone, reportStatusFailed, got.Action, got.Status)
	}
	if len(got.Errors) != 1 || !strings.Contains(got.Errors[0], "Problem trying to clone") {
		t.Errorf("Expected the clone error, got %v", got.Errors)
	}
}

func TestRepositoryProcessor_ResultForPull(t *testing.T) {
	dir := setUpReportTest(t)
	existingClone(t, dir)

	got, _ := processOne(t, NewExtendedMockGit(), testRepo())

	if got.Action != reportActionPull || got.Status != reportStatusSuccess {
		t.Errorf("Expected action %q status %q, got %q %q", reportActionPull, reportStatusSuccess, got.Action, got.Status)
	}
	if got.NewCommits != 2 {
		t.Errorf("Expected 2 new commits, got %d", got.NewCommits)
	}
}

func TestRepositoryProcessor_ResultForBackupAndNoCleanModes(t *testing.T) {
	for env, action := range map[string]string{"GHORG_BACKUP": reportActionUpdateRemote, "GHORG_NO_CLEAN": reportActionFetch} {
		t.Run(env, func(t *testing.T) {
			dir := setUpReportTest(t)
			existingClone(t, dir)
			t.Setenv(env, "true")

			got, _ := processOne(t, NewExtendedMockGit(), testRepo())

			if got.Action != action || got.Status != reportStatusSuccess {
				t.Errorf("Expected action %q status %q, got %q %q", action, reportStatusSuccess, got.Action, got.Status)
			}
		})
	}
}

func TestRepositoryProcessor_EmptyWikiIsSkipped(t *testing.T) {
	setUpReportTest(t)
	mockGit := NewExtendedMockGit()
	mockGit.shouldFailClone = true
	repo := testRepo()
	repo.IsWiki = true

	got, _ := processOne(t, mockGit, repo)

	if got.Type != "wiki" || got.Status != reportStatusSkipped {
		t.Errorf("Expected type wiki status %q, got %q %q", reportStatusSkipped, got.Type, got.Status)
	}
	if len(got.Infos) != 1 || len(got.Errors) != 0 {
		t.Errorf("Expected 1 info and no errors, got infos %v errors %v", got.Infos, got.Errors)
	}
}

func TestRepositoryProcessor_ProtectedRepoIsSkippedWithReason(t *testing.T) {
	dir := setUpReportTest(t)
	existingClone(t, dir)
	t.Setenv("GHORG_PROTECT_LOCAL", "true")
	mockGit := NewExtendedMockGit()
	mockGit.shouldReturnDirtyStatus = true

	got, stats := processOne(t, mockGit, testRepo())

	if got.Action != reportActionPull || got.Status != reportStatusSkipped {
		t.Errorf("Expected action %q status %q, got %q %q", reportActionPull, reportStatusSkipped, got.Action, got.Status)
	}
	if len(got.Infos) != 1 || !strings.Contains(got.Infos[0], "--protect-local") {
		t.Errorf("Expected the --protect-local reason in infos, got %v", got.Infos)
	}
	// The reason is only for the report, it must not change the exit code GHORG_EXIT_CODE_ON_CLONE_INFOS sets
	if len(stats.CloneInfos) != 0 {
		t.Errorf("Expected no clone infos, got %v", stats.CloneInfos)
	}
}

func TestRepositoryProcessor_PruneUntouchedRecordsNoResult(t *testing.T) {
	setUpReportTest(t)
	t.Setenv("GHORG_PRUNE_UNTOUCHED", "true")
	processor := NewRepositoryProcessor(NewExtendedMockGit())
	repo := testRepo()

	processor.ProcessRepository(&repo, map[string]bool{}, false, repo.Name, 0)

	if results := processor.GetResults(); len(results) != 0 {
		t.Errorf("Expected no results with --prune-untouched, got %+v", results)
	}
}

func TestRepositoryProcessor_MessagesStayWithTheirRepo(t *testing.T) {
	setUpReportTest(t)
	mockGit := NewExtendedMockGit()
	mockGit.failCloneNames = map[string]bool{}
	var repos []scm.Repo
	for i := range 40 {
		name := fmt.Sprintf("repo-%02d", i)
		if i%2 == 0 {
			mockGit.failCloneNames[name] = true
		}
		repos = append(repos, scm.Repo{Name: name, URL: "https://github.com/org/" + name, CloneBranch: "main"})
	}
	processor := NewRepositoryProcessor(mockGit)

	var wg sync.WaitGroup
	for i := range repos {
		wg.Add(1)
		go func(repo scm.Repo, index int) {
			defer wg.Done()
			processor.ProcessRepository(&repo, map[string]bool{}, false, repo.Name, index)
		}(repos[i], i)
	}
	wg.Wait()

	results := processor.GetResults()
	if len(results) != len(repos) {
		t.Fatalf("Expected %d results, got %d", len(repos), len(results))
	}
	for _, r := range results {
		if mockGit.failCloneNames[r.Name] {
			if r.Status != reportStatusFailed || len(r.Errors) != 1 || !strings.Contains(r.Errors[0], r.URL) {
				t.Errorf("Expected %s to fail with its own error, got status %q errors %v", r.Name, r.Status, r.Errors)
			}
		} else if r.Status != reportStatusSuccess || len(r.Errors) != 0 {
			t.Errorf("Expected %s to succeed with no errors, got status %q errors %v", r.Name, r.Status, r.Errors)
		}
	}
}

func TestNewCloneReport_SortsReposAndCountsStatuses(t *testing.T) {
	results := []RepoResult{
		{Name: "c", Path: "/out/c", Status: reportStatusFailed},
		{Name: "a", Path: "/out/a", Status: reportStatusSuccess},
		{Name: "b", Path: "/out/b", Status: reportStatusSkipped},
		{Name: "d", Path: "/out/d", Status: reportStatusSuccess},
	}

	report := newCloneReport(results, time.Now(), time.Now())

	var paths []string
	for _, r := range report.Repos {
		paths = append(paths, r.Path)
	}
	if strings.Join(paths, ",") != "/out/a,/out/b,/out/c,/out/d" {
		t.Errorf("Expected repos sorted by path, got %v", paths)
	}
	want := CloneReportSummary{Total: 4, Success: 2, Skipped: 1, Failed: 1}
	if report.Summary != want {
		t.Errorf("Expected summary %+v, got %+v", want, report.Summary)
	}
}

func TestNewCloneReport_EmptyListsAreArraysInJSON(t *testing.T) {
	empty, err := json.Marshal(newCloneReport(nil, time.Now(), time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(empty), `"repos":[]`) {
		t.Errorf("Expected an empty repos array, got %s", empty)
	}

	withRepo, err := json.Marshal(newCloneReport([]RepoResult{{Name: "a", Path: "/out/a"}}, time.Now(), time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(withRepo), `"errors":[]`) || !strings.Contains(string(withRepo), `"infos":[]`) {
		t.Errorf("Expected empty errors and infos arrays, got %s", withRepo)
	}
}

func TestWriteCloneReport_ReplacesPreviousReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, []byte("previous run"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := newCloneReport([]RepoResult{{Name: "a", Path: "/out/a", Status: reportStatusSuccess}}, time.Now(), time.Now())

	if err := writeCloneReport(path, report); err != nil {
		t.Fatalf("writeCloneReport: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got CloneReport
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Report is not valid JSON: %v\n%s", err, data)
	}
	if len(got.Repos) != 1 || got.Repos[0].Name != "a" {
		t.Errorf("Expected the new report, got %+v", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("Expected only the report in %s, got %v", dir, entries)
	}
}

func TestWriteCloneReport_MissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "report.json")
	if err := writeCloneReport(path, newCloneReport(nil, time.Now(), time.Now())); err == nil {
		t.Error("Expected an error when the report directory does not exist")
	}
}

func TestPrepareCloneReport(t *testing.T) {
	t.Cleanup(UnsetEnv("GHORG_"))

	t.Run("unset does nothing", func(t *testing.T) {
		if err := prepareCloneReport(); err != nil {
			t.Errorf("Expected no error, got %v", err)
		}
	})

	t.Run("removes the previous report and makes the path absolute", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.WriteFile("report.json", []byte("previous run"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GHORG_REPORT_FILE", "report.json")

		if err := prepareCloneReport(); err != nil {
			t.Fatalf("prepareCloneReport: %v", err)
		}

		if _, err := os.Stat("report.json"); !os.IsNotExist(err) {
			t.Error("Expected the previous report to be removed")
		}
		want, _ := filepath.Abs("report.json")
		if got := os.Getenv("GHORG_REPORT_FILE"); got != want {
			t.Errorf("Expected GHORG_REPORT_FILE %q, got %q", want, got)
		}
	})

	t.Run("no previous report", func(t *testing.T) {
		t.Setenv("GHORG_REPORT_FILE", filepath.Join(t.TempDir(), "report.json"))
		if err := prepareCloneReport(); err != nil {
			t.Errorf("Expected no error, got %v", err)
		}
	})
}

func readCloneReport(t *testing.T, path string) CloneReport {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Expected a report at %s: %v", path, err)
	}
	var report CloneReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("Report is not valid JSON: %v\n%s", err, data)
	}
	return report
}

func TestCloneAllRepos_WritesReportWithPrunedClones(t *testing.T) {
	root := setUpPruneScenario(t, nil, nil)
	reportPath := filepath.Join(t.TempDir(), "report.json")
	_ = os.Setenv("GHORG_REPORT_FILE", reportPath)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	_ = os.Setenv("GHORG_PRUNE", "true")
	_ = os.Setenv("GHORG_PRUNE_NO_CONFIRM", "true")
	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")
	removedOnRemote := filepath.Join(root, "removed-on-remote")
	setUpGitRepository(t, removedOnRemote, false)
	previousTarget := targetCloneSource
	targetCloneSource = "acme"
	t.Cleanup(func() { targetCloneSource = previousTarget })
	commandStartTime = time.Now()

	CloneAllRepos(NewMockGit(), []scm.Repo{{Name: "repo01", URL: "https://github.com/acme/repo01.git", CloneBranch: "main"}})

	report := readCloneReport(t, reportPath)
	if report.Target != "acme" || report.OutputDir != root || report.GhorgVersion == "" {
		t.Errorf("Unexpected report header: %+v", report)
	}
	if report.StartedAt.IsZero() || report.FinishedAt.Before(report.StartedAt) {
		t.Errorf("Unexpected report times: started %v finished %v", report.StartedAt, report.FinishedAt)
	}
	if len(report.Repos) != 2 {
		t.Fatalf("Expected 2 repos in the report, got %+v", report.Repos)
	}
	byName := map[string]RepoResult{}
	for _, r := range report.Repos {
		byName[r.Name] = r
	}
	if r := byName["repo01"]; r.Action != reportActionClone || r.Status != reportStatusSuccess {
		t.Errorf("Expected repo01 cloned, got %+v", r)
	}
	if r := byName["removed-on-remote"]; r.Action != reportActionPrune || r.Status != reportStatusSuccess || r.Path != removedOnRemote {
		t.Errorf("Expected removed-on-remote pruned, got %+v", r)
	}
	if want := (CloneReportSummary{Total: 2, Success: 2}); report.Summary != want {
		t.Errorf("Expected summary %+v, got %+v", want, report.Summary)
	}
}

func TestCloneAllRepos_ReportListsUntouchedPrunes(t *testing.T) {
	root := setUpPruneScenario(t, nil, nil)
	reportPath := filepath.Join(t.TempDir(), "report.json")
	_ = os.Setenv("GHORG_REPORT_FILE", reportPath)
	_ = os.Setenv("GHORG_CONCURRENCY", "1")
	_ = os.Setenv("GHORG_PRUNE_UNTOUCHED", "true")
	_ = os.Setenv("GHORG_PRUNE_UNTOUCHED_NO_CONFIRM", "true")
	_ = os.Setenv("GHORG_DONT_EXIT_UNDER_TEST", "true")
	untouched := filepath.Join(root, "repo01")
	if err := os.MkdirAll(untouched, 0o755); err != nil {
		t.Fatal(err)
	}
	commandStartTime = time.Now()

	// The mock reports no local branches, so the clone counts as untouched
	CloneAllRepos(NewMockGit(), []scm.Repo{
		{Name: "repo01", URL: "https://github.com/acme/repo01.git", CloneBranch: "main"},
		{Name: "repo02", URL: "https://github.com/acme/repo02.git", CloneBranch: "main"},
	})

	report := readCloneReport(t, reportPath)
	if len(report.Repos) != 1 {
		t.Fatalf("Expected only the pruned clone in the report, got %+v", report.Repos)
	}
	if r := report.Repos[0]; r.Name != "repo01" || r.Path != untouched || r.Action != reportActionPrune || r.Status != reportStatusSuccess {
		t.Errorf("Expected repo01 pruned, got %+v", r)
	}
}
