package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/gabrie30/ghorg/scm"
)

// Actions ghorg takes on a repo, as written to the clone report
const (
	reportActionClone        = "clone"
	reportActionPull         = "pull"
	reportActionFetch        = "fetch"
	reportActionUpdateRemote = "update_remote"
	reportActionPrune        = "prune"
)

// Outcomes of an action, as written to the clone report
const (
	reportStatusSuccess = "success"
	reportStatusSkipped = "skipped"
	reportStatusFailed  = "failed"
)

// reportActionVerbs are the words the console uses for each action, e.g. "Success cloning ..."
var reportActionVerbs = map[string]string{
	reportActionClone:        "cloning",
	reportActionPull:         "pulling",
	reportActionFetch:        "fetching",
	reportActionUpdateRemote: "updating remote",
}

// RepoResult is what happened to one repo during a clone. It is one entry in the GHORG_REPORT_FILE.
type RepoResult struct {
	Name string `json:"name"`
	// Type is repo, wiki, snippet or gist. Not set for prune entries.
	Type string `json:"type,omitempty"`
	// URL never contains a token, it is the URL ghorg sets as the remote of the clone
	URL        string   `json:"url,omitempty"`
	Path       string   `json:"path"`
	Branch     string   `json:"branch,omitempty"`
	Action     string   `json:"action"`
	Status     string   `json:"status"`
	NewCommits int      `json:"new_commits"`
	Errors     []string `json:"errors"`
	Infos      []string `json:"infos"`
}

// CloneReportSummary counts the repos in a clone report by status
type CloneReportSummary struct {
	Total   int `json:"total"`
	Success int `json:"success"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// CloneReport is the JSON document written to GHORG_REPORT_FILE at the end of a clone
type CloneReport struct {
	GhorgVersion string             `json:"ghorg_version"`
	StartedAt    time.Time          `json:"started_at"`
	FinishedAt   time.Time          `json:"finished_at"`
	SCMType      string             `json:"scm_type"`
	CloneType    string             `json:"clone_type"`
	Target       string             `json:"target"`
	OutputDir    string             `json:"output_dir"`
	Summary      CloneReportSummary `json:"summary"`
	Repos        []RepoResult       `json:"repos"`
}

func reportRepoType(repo scm.Repo) string {
	switch {
	case repo.IsWiki:
		return "wiki"
	case repo.IsGitLabSnippet:
		return "snippet"
	case repo.IsGitHubGist:
		return "gist"
	default:
		return "repo"
	}
}

// prunedRepoResult reports a local clone ghorg deleted, or failed to delete when err is set
func prunedRepoResult(path string, err error) RepoResult {
	r := RepoResult{Name: filepath.Base(path), Path: path, Action: reportActionPrune, Status: reportStatusSuccess}
	if err != nil {
		r.Status = reportStatusFailed
		r.Errors = []string{fmt.Sprintf("Failed to prune repository at %s: %v", path, err)}
	}
	return r
}

// newCloneReport builds the report of a clone from the result of each repo, sorted by path so the
// report does not change with the order concurrent clones finish in
func newCloneReport(results []RepoResult, startedAt, finishedAt time.Time) CloneReport {
	repos := make([]RepoResult, len(results))
	copy(repos, results)
	sort.SliceStable(repos, func(i, j int) bool { return repos[i].Path < repos[j].Path })

	summary := CloneReportSummary{Total: len(repos)}
	for i := range repos {
		// Empty lists are written as [] so consumers do not have to handle null
		if repos[i].Errors == nil {
			repos[i].Errors = []string{}
		}
		if repos[i].Infos == nil {
			repos[i].Infos = []string{}
		}
		switch repos[i].Status {
		case reportStatusSuccess:
			summary.Success++
		case reportStatusSkipped:
			summary.Skipped++
		case reportStatusFailed:
			summary.Failed++
		}
	}

	return CloneReport{
		GhorgVersion: GetVersion(),
		StartedAt:    startedAt,
		FinishedAt:   finishedAt,
		SCMType:      os.Getenv("GHORG_SCM_TYPE"),
		CloneType:    os.Getenv("GHORG_CLONE_TYPE"),
		Target:       targetCloneSource,
		OutputDir:    outputDirAbsolutePath,
		Summary:      summary,
		Repos:        repos,
	}
}

// writeCloneReport replaces the file at path with the report. It writes a temporary file next to it
// and renames it, so a reader never sees a partly written report.
func writeCloneReport(path string, report CloneReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".ghorg-report-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// prepareCloneReport makes GHORG_REPORT_FILE absolute and removes the report of a previous run, so a
// run that stops before it writes its report does not leave the previous report behind to be read as its own
func prepareCloneReport() error {
	path := os.Getenv("GHORG_REPORT_FILE")
	if path == "" {
		return nil
	}

	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	_ = os.Setenv("GHORG_REPORT_FILE", absolutePath)

	if err := os.Remove(absolutePath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
