package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gabrie30/ghorg/colorlog"
	"github.com/gabrie30/ghorg/git"
	"github.com/gabrie30/ghorg/scm"
)

// Helper function to apply clone delay if configured
func applyCloneDelay(repoURL string) {
	delaySeconds, hasDelay := getCloneDelaySeconds()
	if !hasDelay {
		return
	}

	if os.Getenv("GHORG_DEBUG") != "" {
		colorlog.PrintInfo(fmt.Sprintf("Applying %d second delay before processing %s", delaySeconds, repoURL))
	}
	time.Sleep(time.Duration(delaySeconds) * time.Second)
}

// RepositoryProcessor handles the processing of individual repositories
type RepositoryProcessor struct {
	git            git.Gitter
	stats          *CloneStats
	mutex          *sync.RWMutex
	untouchedRepos []string
	protectedRepos []string
	hostPaths      []string
	results        []RepoResult
}

// CloneStats tracks statistics during clone operations
type CloneStats struct {
	CloneCount           int
	PulledCount          int
	UpdateRemoteCount    int
	NewCommits           int
	UntouchedPrunes      int
	ProtectedCount       int
	TotalDurationSeconds int
	CloneInfos           []string
	CloneErrors          []string
}

// NewRepositoryProcessor creates a new repository processor
func NewRepositoryProcessor(git git.Gitter) *RepositoryProcessor {
	return &RepositoryProcessor{
		git:   git,
		stats: &CloneStats{},
		mutex: &sync.RWMutex{},
	}
}

// ProcessRepository handles the cloning or updating of a single repository
func (rp *RepositoryProcessor) ProcessRepository(repo *scm.Repo, repoNameWithCollisions map[string]bool, hasCollisions bool, repoSlug string, index int) {
	// Update repo slug for collisions if needed
	finalRepoSlug := rp.handleNameCollisions(*repo, repoNameWithCollisions, hasCollisions, repoSlug, index)

	// Set the final host path
	repo.HostPath = rp.buildHostPath(*repo, finalRepoSlug)
	rp.addHostPath(repo.HostPath)

	// Collects the messages for this repo while it is processed, for the GHORG_REPORT_FILE
	res := &RepoResult{}
	rp.moveArchivedClone(repo, res)

	// Handle prune untouched logic
	if rp.shouldPruneUntouched(repo) {
		return
	}

	// Skip if prune untouched is active (only prune, don't clone). CloneAllRepos reports the repos it deletes.
	if os.Getenv("GHORG_PRUNE_UNTOUCHED") == "true" {
		return
	}

	// Apply clone delay if configured (before any repository operations)
	applyCloneDelay(repo.URL)

	// Determine if this repo exists locally
	repoWillBePulled := repoExistsLocally(*repo)

	// Process the repository (clone or update)
	var success bool
	if repoWillBePulled {
		success = rp.handleExistingRepository(repo, res)
	} else {
		success = rp.handleNewRepository(repo, res)
	}
	rp.addResult(repo, res, success)
	if !success {
		return
	}

	// Print unified success message (matching original behavior)
	action := reportActionVerbs[res.Action]
	if repoWillBePulled && repo.Commits.CountDiff > 0 {
		colorlog.PrintSuccess(fmt.Sprintf("Success %s %s, branch: %s, new commits: %d", action, repo.URL, repo.CloneBranch, repo.Commits.CountDiff))
	} else {
		colorlog.PrintSuccess(fmt.Sprintf("Success %s %s, branch: %s", action, repo.URL, repo.CloneBranch))
	}
}

// handleNameCollisions manages repository name collisions
func (rp *RepositoryProcessor) handleNameCollisions(repo scm.Repo, repoNameWithCollisions map[string]bool, hasCollisions bool, repoSlug string, index int) string {
	if !hasCollisions {
		return rp.addSuffixesIfNeeded(repo, repoSlug)
	}

	rp.mutex.Lock()
	var inHash bool
	if repo.IsGitLabSnippet && !repo.IsGitLabRootLevelSnippet {
		inHash = repoNameWithCollisions[repo.GitLabSnippetInfo.NameOfRepo]
	} else {
		inHash = repoNameWithCollisions[repo.Name]
	}
	rp.mutex.Unlock()

	if inHash {
		// Replace both forward slashes and backslashes with underscores for cross-platform compatibility
		pathWithUnderscores := strings.ReplaceAll(repo.Path, "/", "_")
		pathWithUnderscores = strings.ReplaceAll(pathWithUnderscores, "\\", "_")
		repoSlug = trimCollisionFilename(pathWithUnderscores)
		repoSlug = rp.addSuffixesIfNeeded(repo, repoSlug)

		rp.mutex.Lock()
		slugCollision := repoNameWithCollisions[repoSlug]
		rp.mutex.Unlock()

		if slugCollision {
			repoSlug = fmt.Sprintf("_%v_%v", strconv.Itoa(index), repoSlug)
		} else {
			rp.mutex.Lock()
			repoNameWithCollisions[repoSlug] = true
			rp.mutex.Unlock()
		}
	}

	return rp.addSuffixesIfNeeded(repo, repoSlug)
}

// addSuffixesIfNeeded adds appropriate suffixes for wikis and snippets
func (rp *RepositoryProcessor) addSuffixesIfNeeded(repo scm.Repo, repoSlug string) string {
	if repo.IsWiki && !strings.HasSuffix(repoSlug, ".wiki") {
		repoSlug = repoSlug + ".wiki"
	}

	if repo.IsGitLabSnippet && !repo.IsGitLabRootLevelSnippet && !strings.HasSuffix(repoSlug, ".snippets") {
		repoSlug = repoSlug + ".snippets"
	}

	return repoSlug
}

// buildHostPath constructs the final host path for the repository
func (rp *RepositoryProcessor) buildHostPath(repo scm.Repo, repoSlug string) string {
	if repo.IsGitLabRootLevelSnippet {
		return filepath.Join(outputDirAbsolutePath, "_ghorg_root_level_snippets", repo.GitLabSnippetInfo.Title+"-"+repo.GitLabSnippetInfo.ID)
	}

	if repo.IsGitLabSnippet {
		return filepath.Join(outputDirAbsolutePath, archivedDir(repo), repoSlug, repo.GitLabSnippetInfo.Title+"-"+repo.GitLabSnippetInfo.ID)
	}

	return filepath.Join(outputDirAbsolutePath, archivedDir(repo), repoSlug)
}

// archiveDirName is the folder inside the output directory that --output-dir-archived clones archived repos into
const archiveDirName = "_ghorg_archive"

// archivedDir is _ghorg_archive when an archived repo is kept out of the main clone directory. --skip-archived wins, so a skipped repo never reaches here. With --preserve-dir the group's folders stay inside it. Wikis and snippets of an archived repo follow it.
func archivedDir(repo scm.Repo) string {
	if !repo.IsArchived || os.Getenv("GHORG_SKIP_ARCHIVED") == "true" || os.Getenv("GHORG_OUTPUT_DIR_ARCHIVED") != "true" {
		return ""
	}
	return archiveDirName
}

// otherArchivePath returns where hostPath would be on the other side of _ghorg_archive: inside it when hostPath is
// outside, and outside it when hostPath is inside. It returns "" for a path that is not in the output directory.
func otherArchivePath(hostPath string) string {
	rel, err := filepath.Rel(outputDirAbsolutePath, hostPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}

	first, rest, _ := strings.Cut(rel, string(filepath.Separator))
	if first == archiveDirName {
		if rest == "" {
			return ""
		}
		return filepath.Join(outputDirAbsolutePath, rest)
	}
	return filepath.Join(outputDirAbsolutePath, archiveDirName, rel)
}

// moveArchivedClone moves an existing clone into or out of _ghorg_archive when the repo was archived or unarchived, or
// --output-dir-archived was turned on or off. The clone is then updated in place instead of cloned again, and is not
// left behind at the old path for --prune to delete.
func (rp *RepositoryProcessor) moveArchivedClone(repo *scm.Repo, res *RepoResult) {
	if repoExistsLocally(*repo) {
		return
	}

	from := otherArchivePath(repo.HostPath)
	if from == "" {
		return
	}
	if _, err := os.Stat(from); err != nil || !isGitRepository(from) {
		return
	}

	if err := os.MkdirAll(filepath.Dir(repo.HostPath), 0o700); err != nil {
		rp.addError(res, fmt.Sprintf("Could not move %s to %s, it will be cloned again. Error: %v", from, repo.HostPath, err))
		return
	}
	if err := os.Rename(from, repo.HostPath); err != nil {
		rp.addError(res, fmt.Sprintf("Could not move %s to %s, it will be cloned again. Error: %v", from, repo.HostPath, err))
		return
	}
	colorlog.PrintInfo(fmt.Sprintf("Moved %s to %s", from, repo.HostPath))
}

// shouldPruneUntouched determines if a repository should be pruned as untouched
func (rp *RepositoryProcessor) shouldPruneUntouched(repo *scm.Repo) bool {
	if os.Getenv("GHORG_PRUNE_UNTOUCHED") != "true" || !repoExistsLocally(*repo) {
		return false
	}

	// Fetch and check branches
	_ = rp.git.FetchCloneBranch(*repo)

	branches, err := rp.git.Branch(*repo)
	if err != nil {
		colorlog.PrintError(fmt.Sprintf("Failed to list local branches for repository %s: %v", repo.Name, err))
		return false
	}

	// Delete if it has no branches
	if branches == "" {
		rp.mutex.Lock()
		rp.untouchedRepos = append(rp.untouchedRepos, repo.HostPath)
		rp.mutex.Unlock()
		return true
	}

	// Skip if multiple branches
	if len(strings.Split(strings.TrimSpace(branches), "\n")) > 1 {
		return false
	}

	// Check for modified changes
	status, err := rp.git.ShortStatus(*repo)
	if err != nil {
		colorlog.PrintError(fmt.Sprintf("Failed to get short status for repository %s: %v", repo.Name, err))
		return false
	}

	if status != "" {
		return false
	}

	// Check for new commits on the branch that exist locally but not on the remote
	commits, err := rp.git.RevListCompare(*repo, "HEAD", "@{u}")
	if err != nil {
		colorlog.PrintError(fmt.Sprintf("Failed to get commit differences for repository %s. The repository may be empty or does not have a .git directory. Error: %v", repo.Name, err))
		return false
	}

	if commits != "" {
		return false
	}

	rp.mutex.Lock()
	rp.untouchedRepos = append(rp.untouchedRepos, repo.HostPath)
	rp.mutex.Unlock()
	return true
}

// hasLocalChanges checks if a repository has uncommitted changes or unpushed commits
// Returns: hasChanges bool, reason string, error
func (rp *RepositoryProcessor) hasLocalChanges(repo *scm.Repo) (bool, string, error) {
	// Check for uncommitted changes (modified files, staged changes, untracked files)
	status, err := rp.git.ShortStatus(*repo)
	if err != nil {
		return false, "", err
	}
	if status != "" {
		return true, "uncommitted changes", nil
	}

	// Check for unpushed commits (commits ahead of remote)
	// An error (e.g., no upstream) means we can't tell, which is not necessarily an error
	commits, err := rp.git.RevListCompare(*repo, "HEAD", "@{u}")
	if err == nil && commits != "" {
		return true, "unpushed commits", nil
	}

	// The pull resets the clone branch to origin, so its unpushed commits count
	// even when another branch is checked out
	commits, err = rp.git.RevListCompare(*repo, "refs/heads/"+repo.CloneBranch, "origin/"+repo.CloneBranch)
	if err == nil && commits != "" {
		return true, "unpushed commits on " + repo.CloneBranch, nil
	}

	return false, "", nil
}

// hasLocalWork extends hasLocalChanges with the work that deleting a clone loses but pulling it
// does not: commits on other local branches or a detached HEAD, and stashes
func (rp *RepositoryProcessor) hasLocalWork(repo *scm.Repo) (bool, string, error) {
	if hasChanges, reason, err := rp.hasLocalChanges(repo); err != nil || hasChanges {
		return hasChanges, reason, err
	}

	localOnly, err := rp.git.HasLocalOnlyCommits(*repo)
	if err != nil {
		return false, "", err
	}
	if localOnly {
		return true, "commits not on the remote", nil
	}

	stashed, err := rp.git.HasStash(*repo)
	if err != nil {
		return false, "", err
	}
	if stashed {
		return true, "stashed changes", nil
	}

	return false, "", nil
}

// handleExistingRepository processes repositories that already exist locally
func (rp *RepositoryProcessor) handleExistingRepository(repo *scm.Repo, res *RepoResult) bool {
	res.Action = reportActionPull

	// The gist API does not report the default branch. Keep the master
	// fallback if the clone has no usable origin/HEAD.
	if repo.IsGitHubGist && os.Getenv("GHORG_BRANCH") == "" {
		if branch, err := rp.git.DefaultBranch(*repo); err == nil {
			repo.CloneBranch = branch
		}
	}

	// Track original branch for restoration when protect-local is enabled
	var originalBranch string
	var shouldRestoreBranch bool

	// Check for local changes if protect-local is enabled
	// Only applies to standard pull mode (backup and no-clean modes are already safe)
	if os.Getenv("GHORG_PROTECT_LOCAL") == "true" {
		if os.Getenv("GHORG_BACKUP") != "true" && os.Getenv("GHORG_NO_CLEAN") != "true" {
			hasChanges, reason, err := rp.hasLocalChanges(repo)
			if err != nil {
				// The clone might hold local work, so leave it alone
				rp.addError(res, fmt.Sprintf("Could not check for local changes, no changes made on: %s Error: %v", repo.Name, err))
				return false
			}
			if hasChanges {
				rp.addProtected(repo.HostPath)
				msg := fmt.Sprintf("Skipping %s: %s (--protect-local)", repo.URL, reason)
				colorlog.PrintInfo(msg)
				// Only for the report, a protected repo is not a clone info and does not change the exit code
				res.Infos = append(res.Infos, msg)
				return false
			}

			// Repo is clean, save current branch for restoration after pull
			originalBranch, err = rp.git.GetCurrentBranch(*repo)
			if err != nil {
				rp.addInfo(res, fmt.Sprintf("Could not get current branch on %s: %v", repo.Name, err))
			} else if originalBranch != "" && originalBranch != "HEAD" && originalBranch != repo.CloneBranch {
				// Only restore if on a different branch than what we'll checkout
				shouldRestoreBranch = true
			}
		}
	}

	// Set origin with credentials
	err := rp.git.SetOriginWithCredentials(*repo)
	if err != nil {
		rp.addError(res, fmt.Sprintf("Problem setting remote with credentials on: %s Error: %v", repo.Name, err))
		return false
	}

	var success bool
	if os.Getenv("GHORG_BACKUP") == "true" {
		res.Action = reportActionUpdateRemote
		success = rp.handleBackupMode(repo, res)
	} else if os.Getenv("GHORG_NO_CLEAN") == "true" {
		res.Action = reportActionFetch
		success = rp.handleNoCleanMode(repo, res)
	} else {
		// Standard pull mode
		success = rp.handleStandardPull(repo, res)
	}

	if success && os.Getenv("GHORG_FETCH_GIT_LFS") == "true" {
		err = rp.git.LfsFetchAll(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to fetch Git LFS: %s Error: %v", repo.URL, err))
			success = false
		}
	}

	// Always reset origin to remove credentials, even if processing failed
	err = rp.git.SetOrigin(*repo)
	if err != nil {
		rp.addError(res, fmt.Sprintf("Problem resetting remote: %s Error: %v", repo.Name, err))
		success = false
	}

	// Restore original branch if protect-local is enabled and we were on a different branch, even
	// after a failure: a failed pull or LFS fetch leaves the clone branch checked out
	if shouldRestoreBranch {
		err = rp.git.CheckoutBranch(*repo, originalBranch)
		if err != nil {
			rp.addInfo(res, fmt.Sprintf("Could not restore branch %s on %s: %v", originalBranch, repo.Name, err))
		}
	}

	if !success {
		return false
	}

	rp.mutex.Lock()
	rp.stats.PulledCount++
	rp.mutex.Unlock()

	return true
}

// handleNewRepository processes repositories that don't exist locally
func (rp *RepositoryProcessor) handleNewRepository(repo *scm.Repo, res *RepoResult) bool {
	res.Action = reportActionClone

	err := rp.git.Clone(*repo)

	// Handle wiki clone attempts that might fail
	if err != nil && repo.IsWiki {
		rp.addInfo(res, fmt.Sprintf("Wiki may be enabled but there was no content to clone: %s Error: %v", repo.URL, err))
		return false
	}

	if err != nil {
		rp.addError(res, fmt.Sprintf("Problem trying to clone: %s Error: %v", repo.URL, err))
		return false
	}

	// Checkout specific branch if specified
	if os.Getenv("GHORG_BRANCH") != "" {
		err := rp.git.Checkout(*repo)
		if err != nil {
			rp.addInfo(res, fmt.Sprintf("Could not checkout out %s, branch may not exist or may not have any contents/commits, no changes to: %s Error: %v", repo.CloneBranch, repo.URL, err))
			return false
		}
	}

	rp.mutex.Lock()
	rp.stats.CloneCount++
	rp.mutex.Unlock()

	// Set origin to remove credentials from URL
	err = rp.git.SetOrigin(*repo)
	if err != nil {
		rp.addError(res, fmt.Sprintf("Problem trying to set remote: %s Error: %v", repo.URL, err))
		return false
	}

	// Fetch all if enabled
	if os.Getenv("GHORG_FETCH_ALL") == "true" {
		// Temporarily restore credentials for fetch-all to work with private repos
		err = rp.git.SetOriginWithCredentials(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to set remote with credentials: %s Error: %v", repo.URL, err))
			return false
		}

		err = rp.git.FetchAll(*repo)
		fetchErr := err // Store fetch error for later reporting

		// Always strip credentials again for security, even if fetch failed
		err = rp.git.SetOrigin(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to reset remote after fetch: %s Error: %v", repo.URL, err))
			return false
		}

		// Report fetch error if it occurred
		if fetchErr != nil {
			rp.addError(res, fmt.Sprintf("Could not fetch remotes: %s Error: %v", repo.URL, fetchErr))
			return false
		}
	}

	if os.Getenv("GHORG_FETCH_GIT_LFS") == "true" {
		// Temporarily restore credentials so LFS can authenticate against the LFS endpoint for private repos
		err = rp.git.SetOriginWithCredentials(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to set remote with credentials: %s Error: %v", repo.URL, err))
			return false
		}

		lfsErr := rp.git.LfsFetchAll(*repo)

		// Always strip credentials again for security, even if the LFS fetch failed
		err = rp.git.SetOrigin(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to reset remote after fetching Git LFS: %s Error: %v", repo.URL, err))
			return false
		}

		if lfsErr != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to fetch Git LFS: %s Error: %v", repo.URL, lfsErr))
			return false
		}
	}

	return true
}

// handleBackupMode processes repositories in backup mode
func (rp *RepositoryProcessor) handleBackupMode(repo *scm.Repo, res *RepoResult) bool {
	err := rp.git.UpdateRemote(*repo)

	if err != nil && repo.IsWiki {
		rp.addInfo(res, fmt.Sprintf("Wiki may be enabled but there was no content to clone on: %s Error: %v", repo.URL, err))
		return false
	}

	if err != nil {
		rp.addError(res, fmt.Sprintf("Could not update remotes: %s Error: %v", repo.URL, err))
		return false
	}

	rp.mutex.Lock()
	rp.stats.UpdateRemoteCount++
	rp.mutex.Unlock()

	return true
}

// handleNoCleanMode processes repositories in no-clean mode
func (rp *RepositoryProcessor) handleNoCleanMode(repo *scm.Repo, res *RepoResult) bool {
	// Fetch all if enabled
	if os.Getenv("GHORG_FETCH_ALL") == "true" {
		// Temporarily restore credentials for fetch-all to work with private repos
		err := rp.git.SetOriginWithCredentials(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to set remote with credentials: %s Error: %v", repo.URL, err))
			return false
		}

		err = rp.git.FetchAll(*repo)
		fetchErr := err // Store fetch error for later reporting

		// Always strip credentials again for security, even if fetch failed
		err = rp.git.SetOrigin(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to reset remote after fetch: %s Error: %v", repo.URL, err))
			return false
		}

		if fetchErr != nil && repo.IsWiki {
			rp.addInfo(res, fmt.Sprintf("Wiki may be enabled but there was no content to clone on: %s Error: %v", repo.URL, fetchErr))
			return false
		}

		if fetchErr != nil {
			rp.addError(res, fmt.Sprintf("Could not fetch remotes: %s Error: %v", repo.URL, fetchErr))
			return false
		}
	}

	return true
}

// handleStandardPull processes repositories in standard pull mode
func (rp *RepositoryProcessor) handleStandardPull(repo *scm.Repo, res *RepoResult) bool {
	// Fetch all if enabled
	if os.Getenv("GHORG_FETCH_ALL") == "true" {
		// Temporarily restore credentials for fetch-all to work with private repos
		err := rp.git.SetOriginWithCredentials(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to set remote with credentials: %s Error: %v", repo.URL, err))
			return false
		}

		err = rp.git.FetchAll(*repo)
		fetchErr := err // Store fetch error for later reporting

		// Always strip credentials again for security, even if fetch failed
		err = rp.git.SetOrigin(*repo)
		if err != nil {
			rp.addError(res, fmt.Sprintf("Problem trying to reset remote after fetch: %s Error: %v", repo.URL, err))
			return false
		}

		// Report fetch error if it occurred
		if fetchErr != nil {
			rp.addError(res, fmt.Sprintf("Could not fetch remotes: %s Error: %v", repo.URL, fetchErr))
			return false
		}
	}

	// Checkout branch
	err := rp.git.Checkout(*repo)
	if err != nil {
		_ = rp.git.FetchCloneBranch(*repo)

		// Retry checkout
		errRetry := rp.git.Checkout(*repo)
		if errRetry != nil {
			hasRemoteHeads, errHasRemoteHeads := rp.git.HasRemoteHeads(*repo)
			if errHasRemoteHeads != nil {
				rp.addError(res, fmt.Sprintf("Could not checkout %s, branch may not exist or may not have any contents/commits, no changes made on: %s Errors: %v %v", repo.CloneBranch, repo.URL, errRetry, errHasRemoteHeads))
				return false
			}
			if hasRemoteHeads {
				rp.addError(res, fmt.Sprintf("Could not checkout %s, branch may not exist or may not have any contents/commits, no changes made on: %s Error: %v", repo.CloneBranch, repo.URL, errRetry))
				return false
			} else {
				rp.addInfo(res, fmt.Sprintf("Could not checkout %s due to repository being empty, no changes made on: %s", repo.CloneBranch, repo.URL))
				return false
			}
		}
	}

	// Get pre-pull commit count
	count, err := rp.git.RepoCommitCount(*repo)
	if err != nil {
		rp.addInfo(res, fmt.Sprintf("Problem trying to get pre pull commit count for on repo: %s", repo.URL))
	}
	repo.Commits.CountPrePull = count

	// Clean
	err = rp.git.Clean(*repo)
	if err != nil {
		rp.addError(res, fmt.Sprintf("Problem running git clean: %s Error: %v", repo.URL, err))
		return false
	}

	// Reset
	err = rp.git.Reset(*repo)
	if err != nil {
		rp.addError(res, fmt.Sprintf("Problem resetting branch: %s for: %s Error: %v", repo.CloneBranch, repo.URL, err))
		return false
	}

	// Pull
	err = rp.git.Pull(*repo)
	if err != nil {
		rp.addError(res, fmt.Sprintf("Problem trying to pull branch: %v for: %s Error: %v", repo.CloneBranch, repo.URL, err))
		return false
	}

	// Get post-pull commit count
	count, err = rp.git.RepoCommitCount(*repo)
	if err != nil {
		rp.addInfo(res, fmt.Sprintf("Problem trying to get post pull commit count for on repo: %s", repo.URL))
	}

	repo.Commits.CountPostPull = count
	repo.Commits.CountDiff = (repo.Commits.CountPostPull - repo.Commits.CountPrePull)

	rp.mutex.Lock()
	rp.stats.NewCommits += repo.Commits.CountDiff
	rp.mutex.Unlock()

	return true
}

// addError adds an error to the stats in a thread-safe manner, and to res, the result of the repo it is about.
// res is only used by the goroutine processing that repo, so it needs no lock.
func (rp *RepositoryProcessor) addError(res *RepoResult, msg string) {
	if res != nil {
		res.Errors = append(res.Errors, msg)
	}
	rp.mutex.Lock()
	rp.stats.CloneErrors = append(rp.stats.CloneErrors, msg)
	rp.mutex.Unlock()
}

// addInfo adds an info message to the stats in a thread-safe manner, and to res, the result of the repo it is about
func (rp *RepositoryProcessor) addInfo(res *RepoResult, msg string) {
	if res != nil {
		res.Infos = append(res.Infos, msg)
	}
	rp.mutex.Lock()
	rp.stats.CloneInfos = append(rp.stats.CloneInfos, msg)
	rp.mutex.Unlock()
}

// addResult records the result of a repo once it is processed. A repo that was not processed is failed
// when it has an error, else skipped, such as an empty wiki or a repo --protect-local kept.
func (rp *RepositoryProcessor) addResult(repo *scm.Repo, res *RepoResult, success bool) {
	res.Name = repo.Name
	res.Type = reportRepoType(*repo)
	res.URL = repo.URL
	res.Path = repo.HostPath
	res.Branch = repo.CloneBranch
	res.NewCommits = repo.Commits.CountDiff
	switch {
	case success:
		res.Status = reportStatusSuccess
	case len(res.Errors) > 0:
		res.Status = reportStatusFailed
	default:
		res.Status = reportStatusSkipped
	}

	rp.mutex.Lock()
	rp.results = append(rp.results, *res)
	rp.mutex.Unlock()
}

// addProtected adds a protected repo and increments the count in a thread-safe manner
func (rp *RepositoryProcessor) addProtected(repoPath string) {
	rp.mutex.Lock()
	rp.protectedRepos = append(rp.protectedRepos, repoPath)
	rp.stats.ProtectedCount++
	rp.mutex.Unlock()
}

func (rp *RepositoryProcessor) addHostPath(hostPath string) {
	rp.mutex.Lock()
	rp.hostPaths = append(rp.hostPaths, hostPath)
	rp.mutex.Unlock()
}

// GetStats returns a copy of the current statistics
func (rp *RepositoryProcessor) GetStats() CloneStats {
	rp.mutex.RLock()
	defer rp.mutex.RUnlock()

	return CloneStats{
		CloneCount:           rp.stats.CloneCount,
		PulledCount:          rp.stats.PulledCount,
		UpdateRemoteCount:    rp.stats.UpdateRemoteCount,
		NewCommits:           rp.stats.NewCommits,
		UntouchedPrunes:      rp.stats.UntouchedPrunes,
		ProtectedCount:       rp.stats.ProtectedCount,
		TotalDurationSeconds: rp.stats.TotalDurationSeconds,
		CloneInfos:           append([]string(nil), rp.stats.CloneInfos...),
		CloneErrors:          append([]string(nil), rp.stats.CloneErrors...),
	}
}

// GetResults returns the result of every repository processed, for the GHORG_REPORT_FILE
func (rp *RepositoryProcessor) GetResults() []RepoResult {
	rp.mutex.RLock()
	defer rp.mutex.RUnlock()
	// Return a copy to prevent external modifications
	return append([]RepoResult(nil), rp.results...)
}

// GetUntouchedRepos returns the list of untouched repositories
func (rp *RepositoryProcessor) GetUntouchedRepos() []string {
	rp.mutex.RLock()
	defer rp.mutex.RUnlock()
	// Return a copy to prevent external modifications
	return append([]string(nil), rp.untouchedRepos...)
}

// GetProtectedRepos returns the list of protected repositories (skipped due to local changes)
func (rp *RepositoryProcessor) GetProtectedRepos() []string {
	rp.mutex.RLock()
	defer rp.mutex.RUnlock()
	// Return a copy to prevent external modifications
	return append([]string(nil), rp.protectedRepos...)
}

// GetHostPaths returns the local path of every repository processed, so prune
// can tell which local clones still belong to a repository on the remote
func (rp *RepositoryProcessor) GetHostPaths() []string {
	rp.mutex.RLock()
	defer rp.mutex.RUnlock()
	// Return a copy to prevent external modifications
	return append([]string(nil), rp.hostPaths...)
}

// SetTotalDuration sets the total duration in seconds for the clone operation
func (rp *RepositoryProcessor) SetTotalDuration(durationSeconds int) {
	rp.mutex.Lock()
	rp.stats.TotalDurationSeconds = durationSeconds
	rp.mutex.Unlock()
}
