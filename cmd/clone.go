// Package cmd encapsulates the logic for all cli commands
package cmd

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gabrie30/ghorg/colorlog"
	"github.com/gabrie30/ghorg/configs"
	"github.com/gabrie30/ghorg/git"
	"github.com/gabrie30/ghorg/scm"
	"github.com/gabrie30/ghorg/utils"
	"github.com/korovkin/limiter"
	"github.com/spf13/cobra"
)

// Helper function to safely parse integer environment variables
func parseIntEnv(envVar string) (int, error) {
	value := os.Getenv(envVar)
	if value == "" {
		return 0, fmt.Errorf("environment variable %s not set", envVar)
	}
	return strconv.Atoi(value)
}

// Helper function to get clone delay configuration
func getCloneDelaySeconds() (int, bool) {
	delaySeconds, err := parseIntEnv("GHORG_CLONE_DELAY_SECONDS")
	if err != nil || delaySeconds <= 0 {
		return 0, false
	}
	return delaySeconds, true
}

// Helper function to check if concurrency should be auto-adjusted for delay
func shouldAutoAdjustConcurrency() (int, bool, bool) {
	delaySeconds, hasDelay := getCloneDelaySeconds()
	if !hasDelay {
		return 0, false, false
	}

	concurrency, err := parseIntEnv("GHORG_CONCURRENCY")
	if err != nil || concurrency <= 1 {
		return delaySeconds, false, false
	}

	return delaySeconds, true, true
}

// syncBoolFlagToEnv mirrors a CLI bool flag onto its corresponding ghorg env
// var. It preserves the documented "CLI > config > default" precedence,
// including explicit --flag=false overrides of a config-enabled flag.
func syncBoolFlagToEnv(cmd *cobra.Command, flagName, envVar string) {
	if !cmd.Flags().Changed(flagName) {
		return
	}
	v, _ := cmd.Flags().GetBool(flagName)
	_ = os.Setenv(envVar, strconv.FormatBool(v))
}

// setTokenFromFlag stores the value of --token in the env var the selected SCM
// reads its token from. When the value is a path to a file, the content of the
// file is stored instead.
func setTokenFromFlag(cmd *cobra.Command) {
	if cmd.Flags().Changed("token") {
		token := cmd.Flag("token").Value.String()
		if configs.IsFilePath(token) {
			token = configs.GetTokenFromFile(token)
		}
		if os.Getenv("GHORG_SCM_TYPE") == "github" {
			_ = os.Setenv("GHORG_GITHUB_TOKEN", token)
		} else if os.Getenv("GHORG_SCM_TYPE") == "gitlab" {
			_ = os.Setenv("GHORG_GITLAB_TOKEN", token)
		} else if os.Getenv("GHORG_SCM_TYPE") == "bitbucket" {
			// Auto-detect token type based on configuration:
			// 1. If GHORG_BITBUCKET_API_EMAIL is set, treat as API token
			// 2. If --bitbucket-username is provided, treat as app password (legacy)
			// 3. If GHORG_BITBUCKET_USERNAME is set but no API email, treat as app password (legacy)
			// 4. Otherwise, treat as API token (new default for Bitbucket Cloud)
			if os.Getenv("GHORG_BITBUCKET_API_EMAIL") != "" {
				// API email explicitly set - use API token auth
				_ = os.Setenv("GHORG_BITBUCKET_API_TOKEN", token)
			} else if cmd.Flags().Changed("bitbucket-username") {
				// Username provided via flag - use app password (legacy)
				_ = os.Setenv("GHORG_BITBUCKET_APP_PASSWORD", token)
			} else if os.Getenv("GHORG_BITBUCKET_USERNAME") != "" && os.Getenv("GHORG_BITBUCKET_API_TOKEN") == "" {
				// Username set in config but no API token - assume app password for backward compat
				_ = os.Setenv("GHORG_BITBUCKET_APP_PASSWORD", token)
			} else {
				// Default to API token for new Bitbucket Cloud authentication
				_ = os.Setenv("GHORG_BITBUCKET_API_TOKEN", token)
			}
		} else if os.Getenv("GHORG_SCM_TYPE") == "gitea" {
			_ = os.Setenv("GHORG_GITEA_TOKEN", token)
		} else if os.Getenv("GHORG_SCM_TYPE") == "codeberg" {
			_ = os.Setenv("GHORG_CODEBERG_TOKEN", token)
		} else if os.Getenv("GHORG_SCM_TYPE") == "sourcehut" {
			_ = os.Setenv("GHORG_SOURCEHUT_TOKEN", token)
		} else if os.Getenv("GHORG_SCM_TYPE") == "phorge" {
			_ = os.Setenv("GHORG_PHORGE_TOKEN", token)
		} else if os.Getenv("GHORG_SCM_TYPE") == "azuredevops" {
			_ = os.Setenv("GHORG_AZUREDEVOPS_TOKEN", token)
		}
	}
}

var cloneCmd = &cobra.Command{
	Use:   "clone [org/user]",
	Short: "Clone user or org repos from GitHub, GitLab, Gitea or Bitbucket",
	Long: `Clone user or org repos from GitHub, GitLab, Gitea or Bitbucket.

CONFIGURATION:
  Configuration values are set with the following precedence (highest to lowest):
  1. Command-line flags (highest priority)
  2. Values in $HOME/.config/ghorg/conf.yaml
  3. Default values (lowest priority)

COMMON USAGE:
  # Clone all repos from a GitHub org
  $ ghorg clone my-org --token=YOUR_TOKEN

  # Clone all repos from a GitLab group
  $ ghorg clone my-group --scm=gitlab --token=YOUR_TOKEN

  # Clone only repos matching a prefix
  $ ghorg clone my-org --match-prefix=frontend --token=YOUR_TOKEN

  # Clone repos with custom output directory
  $ ghorg clone my-org --output-dir=my-custom-dir --token=YOUR_TOKEN

  # Clone a user's repos instead of an org
  $ ghorg clone username --clone-type=user --token=YOUR_TOKEN

  # Clone with SSH protocol instead of HTTPS
  $ ghorg clone my-org --protocol=ssh --token=YOUR_TOKEN

  # Clone only specific repos from a file
  $ ghorg clone my-org --target-repos-path=/path/to/repos.txt --token=YOUR_TOKEN

  # Clone with custom repo filter hook
  $ ghorg clone my-org --repo-filter-hook=/path/to/filter.sh --token=YOUR_TOKEN

MORE EXAMPLES:
  For complete examples of how to clone repos from each SCM provider, run:
  $ ghorg examples github
  $ ghorg examples gitlab
  $ ghorg examples bitbucket
  $ ghorg examples gitea

  Or see: https://github.com/gabrie30/ghorg/tree/master/examples
`,
	Run: cloneFunc,
}

var cachedDirSizeMB float64
var isDirSizeCached bool
var commandStartTime time.Time

func cloneFunc(cmd *cobra.Command, argz []string) {
	// Record start time for the entire command duration including SCM API calls
	commandStartTime = time.Now()

	if cmd.Flags().Changed("path") {
		absolutePath := configs.EnsureTrailingSlashOnFilePath((cmd.Flag("path").Value.String()))
		_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", absolutePath)
	}

	if cmd.Flags().Changed("protocol") {
		protocol := cmd.Flag("protocol").Value.String()
		_ = os.Setenv("GHORG_CLONE_PROTOCOL", protocol)
	}

	if cmd.Flags().Changed("branch") {
		_ = os.Setenv("GHORG_BRANCH", cmd.Flag("branch").Value.String())
	}

	if cmd.Flags().Changed("github-token-from-github-app") {
		_ = os.Setenv("GHORG_GITHUB_TOKEN_FROM_GITHUB_APP", cmd.Flag("github-token-from-github-app").Value.String())
	}

	if cmd.Flags().Changed("github-app-pem-path") {
		_ = os.Setenv("GHORG_GITHUB_APP_PEM_PATH", cmd.Flag("github-app-pem-path").Value.String())
	}

	if cmd.Flags().Changed("github-app-installation-id") {
		_ = os.Setenv("GHORG_GITHUB_APP_INSTALLATION_ID", cmd.Flag("github-app-installation-id").Value.String())
	}

	if cmd.Flags().Changed("github-filter-language") {
		_ = os.Setenv("GHORG_GITHUB_FILTER_LANGUAGE", cmd.Flag("github-filter-language").Value.String())
	}

	if cmd.Flags().Changed("github-repo-list-concurrency") {
		_ = os.Setenv("GHORG_GITHUB_REPO_LIST_CONCURRENCY", cmd.Flag("github-repo-list-concurrency").Value.String())
	}

	if cmd.Flags().Changed("github-app-id") {
		_ = os.Setenv("GHORG_GITHUB_APP_ID", cmd.Flag("github-app-id").Value.String())
	}

	if cmd.Flags().Changed("bitbucket-username") {
		_ = os.Setenv("GHORG_BITBUCKET_USERNAME", cmd.Flag("bitbucket-username").Value.String())
	}

	if cmd.Flags().Changed("bitbucket-api-email") {
		_ = os.Setenv("GHORG_BITBUCKET_API_EMAIL", cmd.Flag("bitbucket-api-email").Value.String())
	}

	if cmd.Flags().Changed("clone-type") {
		cloneType := strings.ToLower(cmd.Flag("clone-type").Value.String())
		_ = os.Setenv("GHORG_CLONE_TYPE", cloneType)
	}

	if cmd.Flags().Changed("scm") {
		scmType := strings.ToLower(cmd.Flag("scm").Value.String())
		_ = os.Setenv("GHORG_SCM_TYPE", scmType)
	}

	if cmd.Flags().Changed("github-user-option") {
		opt := cmd.Flag("github-user-option").Value.String()
		_ = os.Setenv("GHORG_GITHUB_USER_OPTION", opt)
	}

	if cmd.Flags().Changed("base-url") {
		url := cmd.Flag("base-url").Value.String()
		_ = os.Setenv("GHORG_SCM_BASE_URL", url)
	}

	if cmd.Flags().Changed("concurrency") {
		f := cmd.Flag("concurrency").Value.String()
		_ = os.Setenv("GHORG_CONCURRENCY", f)
	}

	if cmd.Flags().Changed("clone-delay-seconds") {
		f := cmd.Flag("clone-delay-seconds").Value.String()
		_ = os.Setenv("GHORG_CLONE_DELAY_SECONDS", f)
	}

	if cmd.Flags().Changed("rate-limit-wait-seconds") {
		f := cmd.Flag("rate-limit-wait-seconds").Value.String()
		_ = os.Setenv("GHORG_RATE_LIMIT_WAIT_SECONDS", f)
	}

	if cmd.Flags().Changed("rate-limit-retries") {
		f := cmd.Flag("rate-limit-retries").Value.String()
		_ = os.Setenv("GHORG_RATE_LIMIT_RETRIES", f)
	}

	if cmd.Flags().Changed("clone-depth") {
		f := cmd.Flag("clone-depth").Value.String()
		_ = os.Setenv("GHORG_CLONE_DEPTH", f)
	}

	if cmd.Flags().Changed("exit-code-on-clone-infos") {
		f := cmd.Flag("exit-code-on-clone-infos").Value.String()
		_ = os.Setenv("GHORG_EXIT_CODE_ON_CLONE_INFOS", f)
	}

	if cmd.Flags().Changed("exit-code-on-clone-issues") {
		f := cmd.Flag("exit-code-on-clone-issues").Value.String()
		_ = os.Setenv("GHORG_EXIT_CODE_ON_CLONE_ISSUES", f)
	}

	if cmd.Flags().Changed("topics") {
		topics := cmd.Flag("topics").Value.String()
		_ = os.Setenv("GHORG_TOPICS", topics)
	}

	if cmd.Flags().Changed("match-prefix") {
		prefix := cmd.Flag("match-prefix").Value.String()
		_ = os.Setenv("GHORG_MATCH_PREFIX", prefix)
	}

	if cmd.Flags().Changed("exclude-match-prefix") {
		prefix := cmd.Flag("exclude-match-prefix").Value.String()
		_ = os.Setenv("GHORG_EXCLUDE_MATCH_PREFIX", prefix)
	}

	if cmd.Flags().Changed("gitlab-group-exclude-match-regex") {
		prefix := cmd.Flag("gitlab-group-exclude-match-regex").Value.String()
		_ = os.Setenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX", prefix)
	}

	if cmd.Flags().Changed("gitlab-group-match-regex") {
		regex := cmd.Flag("gitlab-group-match-regex").Value.String()
		_ = os.Setenv("GHORG_GITLAB_GROUP_MATCH_REGEX", regex)
	}

	if cmd.Flags().Changed("match-regex") {
		regex := cmd.Flag("match-regex").Value.String()
		_ = os.Setenv("GHORG_MATCH_REGEX", regex)
	}

	if cmd.Flags().Changed("exclude-match-regex") {
		regex := cmd.Flag("exclude-match-regex").Value.String()
		_ = os.Setenv("GHORG_EXCLUDE_MATCH_REGEX", regex)
	}

	if cmd.Flags().Changed("ghorgignore-path") {
		path := cmd.Flag("ghorgignore-path").Value.String()
		_ = os.Setenv("GHORG_IGNORE_PATH", path)
	}

	if cmd.Flags().Changed("ghorgonly-path") {
		path := cmd.Flag("ghorgonly-path").Value.String()
		_ = os.Setenv("GHORG_ONLY_PATH", path)
	}

	if cmd.Flags().Changed("target-repos-path") {
		path := cmd.Flag("target-repos-path").Value.String()
		_ = os.Setenv("GHORG_TARGET_REPOS_PATH", path)
	}

	if cmd.Flags().Changed("repo-filter-hook") {
		hook := cmd.Flag("repo-filter-hook").Value.String()
		_ = os.Setenv("GHORG_REPO_FILTER_HOOK", hook)
	}

	if cmd.Flags().Changed("git-filter") {
		filter := cmd.Flag("git-filter").Value.String()
		_ = os.Setenv("GHORG_GIT_FILTER", filter)
	}

	if cmd.Flags().Changed("report-file") {
		_ = os.Setenv("GHORG_REPORT_FILE", cmd.Flag("report-file").Value.String())
	}

	syncBoolFlagToEnv(cmd, "preserve-scm-hostname", "GHORG_PRESERVE_SCM_HOSTNAME")
	syncBoolFlagToEnv(cmd, "skip-archived", "GHORG_SKIP_ARCHIVED")
	syncBoolFlagToEnv(cmd, "output-dir-archived", "GHORG_OUTPUT_DIR_ARCHIVED")
	syncBoolFlagToEnv(cmd, "stats-enabled", "GHORG_STATS_ENABLED")
	syncBoolFlagToEnv(cmd, "no-clean", "GHORG_NO_CLEAN")
	syncBoolFlagToEnv(cmd, "prune", "GHORG_PRUNE")
	syncBoolFlagToEnv(cmd, "prune-no-confirm", "GHORG_PRUNE_NO_CONFIRM")
	syncBoolFlagToEnv(cmd, "prune-untouched", "GHORG_PRUNE_UNTOUCHED")
	syncBoolFlagToEnv(cmd, "prune-untouched-no-confirm", "GHORG_PRUNE_UNTOUCHED_NO_CONFIRM")
	syncBoolFlagToEnv(cmd, "fetch-all", "GHORG_FETCH_ALL")
	syncBoolFlagToEnv(cmd, "fetch-git-lfs", "GHORG_FETCH_GIT_LFS")
	syncBoolFlagToEnv(cmd, "fetch-prune", "GHORG_FETCH_PRUNE")
	syncBoolFlagToEnv(cmd, "include-submodules", "GHORG_INCLUDE_SUBMODULES")
	syncBoolFlagToEnv(cmd, "dry-run", "GHORG_DRY_RUN")
	syncBoolFlagToEnv(cmd, "include-scm-data", "GHORG_INCLUDE_SCM_DATA")
	syncBoolFlagToEnv(cmd, "clone-wiki", "GHORG_CLONE_WIKI")
	syncBoolFlagToEnv(cmd, "clone-snippets", "GHORG_CLONE_SNIPPETS")
	syncBoolFlagToEnv(cmd, "github-user-gists", "GHORG_GITHUB_USER_GISTS")
	syncBoolFlagToEnv(cmd, "insecure-gitlab-client", "GHORG_INSECURE_GITLAB_CLIENT")
	syncBoolFlagToEnv(cmd, "gitlab-include-shared-projects", "GHORG_GITLAB_INCLUDE_SHARED_PROJECTS")
	syncBoolFlagToEnv(cmd, "insecure-gitea-client", "GHORG_INSECURE_GITEA_CLIENT")
	syncBoolFlagToEnv(cmd, "insecure-codeberg-client", "GHORG_INSECURE_CODEBERG_CLIENT")
	syncBoolFlagToEnv(cmd, "insecure-bitbucket-client", "GHORG_INSECURE_BITBUCKET_CLIENT")
	syncBoolFlagToEnv(cmd, "insecure-sourcehut-client", "GHORG_INSECURE_SOURCEHUT_CLIENT")
	syncBoolFlagToEnv(cmd, "insecure-phorge-client", "GHORG_INSECURE_PHORGE_CLIENT")
	syncBoolFlagToEnv(cmd, "insecure-azuredevops-client", "GHORG_INSECURE_AZUREDEVOPS_CLIENT")
	syncBoolFlagToEnv(cmd, "skip-forks", "GHORG_SKIP_FORKS")
	syncBoolFlagToEnv(cmd, "quiet", "GHORG_QUIET")
	syncBoolFlagToEnv(cmd, "no-token", "GHORG_NO_TOKEN")
	syncBoolFlagToEnv(cmd, "no-dir-size", "GHORG_NO_DIR_SIZE")
	syncBoolFlagToEnv(cmd, "preserve-dir", "GHORG_PRESERVE_DIRECTORY_STRUCTURE")
	syncBoolFlagToEnv(cmd, "backup", "GHORG_BACKUP")
	syncBoolFlagToEnv(cmd, "protect-local", "GHORG_PROTECT_LOCAL")
	syncBoolFlagToEnv(cmd, "pprof", "GHORG_PPROF")
	syncBoolFlagToEnv(cmd, "trace", "GHORG_TRACE")

	// Before anything that can stop the run, so a failed run does not leave the previous report behind
	if err := prepareCloneReport(); err != nil {
		colorlog.PrintErrorAndExit(fmt.Sprintf("Could not remove the previous GHORG_REPORT_FILE: %v", err))
	}

	startProfiling()
	defer stopProfiling()

	if cmd.Flags().Changed("output-dir") {
		d := cmd.Flag("output-dir").Value.String()
		_ = os.Setenv("GHORG_OUTPUT_DIR", d)
	}

	if cmd.Flags().Changed("ssh-hostname") {
		_ = os.Setenv("GHORG_SSH_HOSTNAME", cmd.Flag("ssh-hostname").Value.String())
	}

	if len(argz) < 1 {
		if os.Getenv("GHORG_SCM_TYPE") == "github" && os.Getenv("GHORG_CLONE_TYPE") == "user" {
			argz = append(argz, "")
		} else {
			colorlog.PrintError("You must provide an org or user to clone")
			exitWithProfiles(1)
		}
	}

	configs.GetOrSetToken()

	setTokenFromFlag(cmd)

	err := configs.VerifyTokenSet()
	if err != nil {
		colorlog.PrintError(err)
		exitWithProfiles(1)
	}

	err = configs.VerifyConfigsSetCorrectly()
	if err != nil {
		colorlog.PrintError(err)
		exitWithProfiles(1)
	}

	if os.Getenv("GHORG_PRESERVE_SCM_HOSTNAME") == "true" {
		updateAbsolutePathToCloneToWithHostname()
	}

	setOutputDirName(argz)
	setOuputDirAbsolutePath()
	targetCloneSource = argz[0]

	// Auto-adjust concurrency for clone delay before setup (silently)
	if _, _, shouldAdjust := shouldAutoAdjustConcurrency(); shouldAdjust {
		_ = os.Setenv("GHORG_CONCURRENCY", "1")
		_ = os.Setenv("GHORG_CONCURRENCY_AUTO_ADJUSTED", "true")
	}

	setupRepoClone()
}

func setupRepoClone() {
	// Clear global slices and cached values at the start of each clone operation
	// to prevent memory leaks in long-running processes like reclone-server
	cloneErrors = nil
	cloneInfos = nil
	cachedDirSizeMB = 0
	isDirSizeCached = false

	if err := validateFilterRegexes(); err != nil {
		colorlog.PrintErrorAndExit(err.Error())
	}

	if os.Getenv("GHORG_GITHUB_USER_GISTS") == "true" {
		if os.Getenv("GHORG_SCM_TYPE") != "github" {
			colorlog.PrintErrorAndExit("GHORG_GITHUB_USER_GISTS is only supported for GitHub, please set --scm=github")
		}
		if os.Getenv("GHORG_CLONE_TYPE") != "user" {
			colorlog.PrintErrorAndExit("GHORG_GITHUB_USER_GISTS is only supported for user clones, please set --clone-type=user")
		}

		gistTargets, err := getAllUserGistCloneUrls()
		if err != nil {
			colorlog.PrintError("Encountered an error fetching gists, aborting")
			fmt.Println(err)
			exitWithProfiles(1)
		}

		if len(gistTargets) == 0 {
			colorlog.PrintInfo("No gists found for github user: " + targetCloneSource + ", please verify you have sufficient permissions, double check spelling and try again.")
			exitWithProfiles(0)
		}

		// Clone gists into a ghorg-gists subdirectory within the user's clone directory
		originalOutputDirAbsolutePath := outputDirAbsolutePath
		outputDirAbsolutePath = filepath.Join(originalOutputDirAbsolutePath, "ghorg-gists")
		g := git.NewGit()
		CloneAllRepos(g, gistTargets)
		outputDirAbsolutePath = originalOutputDirAbsolutePath
		return
	}

	var cloneTargets []scm.Repo
	var err error

	if os.Getenv("GHORG_CLONE_TYPE") == "org" {
		cloneTargets, err = getAllOrgCloneUrls()
	} else if os.Getenv("GHORG_CLONE_TYPE") == "user" {
		cloneTargets, err = getAllUserCloneUrls()
	} else {
		colorlog.PrintError("GHORG_CLONE_TYPE not set or unsupported")
		exitWithProfiles(1)
	}

	if err != nil {
		colorlog.PrintError("Encountered an error, aborting")
		fmt.Println(err)
		exitWithProfiles(1)
	}

	if len(cloneTargets) == 0 {
		colorlog.PrintInfo("No repos found for " + os.Getenv("GHORG_SCM_TYPE") + " " + os.Getenv("GHORG_CLONE_TYPE") + ": " + targetCloneSource + ", please verify you have sufficient permissions to clone target repos, double check spelling and try again.")
		exitWithProfiles(0)
	}
	g := git.NewGit()
	CloneAllRepos(g, cloneTargets)
}

func getAllOrgCloneUrls() ([]scm.Repo, error) {
	return getCloneUrls(true)
}

func getAllUserCloneUrls() ([]scm.Repo, error) {
	return getCloneUrls(false)
}

func getAllUserGistCloneUrls() ([]scm.Repo, error) {
	asciiTime()
	PrintConfigs()
	client, err := scm.GetClient("github")
	if err != nil {
		colorlog.PrintError(err)
		exitWithProfiles(1)
	}

	githubClient, ok := client.(scm.Github)
	if !ok {
		colorlog.PrintErrorAndExit("Unable to cast client to GitHub client for gist fetching")
	}

	return githubClient.GetUserGists(targetCloneSource)
}

func getCloneUrls(isOrg bool) ([]scm.Repo, error) {
	asciiTime()
	PrintConfigs()
	scmType := strings.ToLower(os.Getenv("GHORG_SCM_TYPE"))
	if len(scmType) == 0 {
		colorlog.PrintError("GHORG_SCM_TYPE not set")
		exitWithProfiles(1)
	}
	client, err := scm.GetClient(scmType)
	if err != nil {
		colorlog.PrintError(err)
		exitWithProfiles(1)
	}

	if isOrg {
		return client.GetOrgRepos(targetCloneSource)
	}

	return client.GetUserRepos(targetCloneSource)
}

func createDirIfNotExist() {
	if _, err := os.Stat(outputDirAbsolutePath); os.IsNotExist(err) {
		err = os.MkdirAll(os.Getenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO"), 0o700)
		if err != nil {
			panic(err)
		}
	}
}

func repoExistsLocally(repo scm.Repo) bool {
	if _, err := os.Stat(repo.HostPath); os.IsNotExist(err) {
		return false
	}

	return true
}

// initialRepoSlug derives the pre-collision repoSlug for a target. It mirrors
// the selection logic used inside CloneAllRepos so the dry-run preview and the
// actual clone agree on HostPath computation via RepositoryProcessor.
func initialRepoSlug(repo scm.Repo) string {
	// We use this because we dont want spaces in the final directory, using the web address makes it more file friendly
	// In the case of root level snippets we use the title which will have spaces in it, the url uses an ID so its not possible to use name from url
	// With snippets that originate on repos, we use that repo name
	var repoSlug string
	if os.Getenv("GHORG_SCM_TYPE") == "sourcehut" {
		// The URL handling in getAppNameFromURL makes strong presumptions that the URL will end in an
		// extension like '.git', but this is not the case for sourcehut (and possibly other forges).
		repoSlug = repo.Name
	} else if os.Getenv("GHORG_SCM_TYPE") == "azuredevops" {
		// Azure DevOps clone URLs end in /_git/<repo> with no .git suffix, so the URL helper returns "".
		// A name shared by two projects is renamed to Project_repo by hasRepoNameCollisions.
		repoSlug = repo.Name
	} else if os.Getenv("GHORG_SCM_TYPE") == "phorge" {
		// The name is not always the one in the clone URL, repos sharing a name get their monogram appended.
		repoSlug = repo.Name
	} else if repo.IsGitHubGist {
		// Gist folder names are pre-computed in filterGists from the primary filename
		// (without extension, lowercased, with collision suffix appended when needed).
		repoSlug = repo.Name
	} else if repo.IsGitHubStar {
		// Starred repos come from many owners and can share a name, so the folder is
		// always named owner_name. Using it even without a collision keeps folder names
		// stable when a repo with the same name is starred later.
		repoSlug = strings.ReplaceAll(repo.Path, "/", "_")
	} else if repo.IsGitLabSnippet && !repo.IsGitLabRootLevelSnippet {
		repoSlug = getAppNameFromURL(repo.GitLabSnippetInfo.URLOfRepo)
	} else if repo.IsGitLabRootLevelSnippet {
		repoSlug = repo.Name
	} else {
		repoSlug = getAppNameFromURL(repo.URL)
	}

	if !isPathSegmentSafe(repoSlug) {
		log.Fatal("Unsafe path segment found in SCM output")
	}

	return repoSlug
}

func getAppNameFromURL(url string) string {
	withGit := strings.Split(url, "/")
	appName := withGit[len(withGit)-1]
	split := strings.Split(appName, ".")
	return strings.Join(split[0:len(split)-1], ".")
}

func printRemainingMessages() {
	if len(cloneInfos) > 0 {
		colorlog.PrintInfo("\n============ Info ============\n")
		for _, i := range cloneInfos {
			colorlog.PrintInfo(i)
		}
	}

	if len(cloneErrors) > 0 {
		colorlog.PrintError("\n============ Issues ============\n")
		for _, e := range cloneErrors {
			colorlog.PrintError(e)
		}
	}
}

func readTargetReposFile() ([]string, error) {
	file, err := os.Open(os.Getenv("GHORG_TARGET_REPOS_PATH"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, scanner.Err()
}

func readGhorgIgnore() ([]string, error) {
	file, err := os.Open(configs.GhorgIgnoreLocation())
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, scanner.Err()
}

func readGhorgOnly() ([]string, error) {
	file, err := os.Open(configs.GhorgOnlyLocation())
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, scanner.Err()
}

func hasRepoNameCollisions(repos []scm.Repo) (map[string]bool, bool) {

	repoNameWithCollisions := make(map[string]bool)

	if userCloneHasManyOwners() {
		return ownerNameCollisions(repos)
	}

	// GitLab subgroups and Azure DevOps projects can each hold a repo with the same name
	scmType := os.Getenv("GHORG_SCM_TYPE")
	if os.Getenv("GHORG_GITLAB_TOKEN") == "" && scmType != "gitlab" && scmType != "azuredevops" {
		return repoNameWithCollisions, false
	}

	if os.Getenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE") == "true" {
		return repoNameWithCollisions, false
	}

	hasCollisions := false
	firstWithFolder := make(map[string]scm.Repo)

	for _, repo := range repos {

		// Snippets should never have collions because we append the snippet id to the directory name
		if repo.IsGitLabSnippet {
			continue
		}

		if repo.IsWiki {
			continue
		}

		if _, ok := repoNameWithCollisions[repo.Name]; ok {
			repoNameWithCollisions[repo.Name] = true
			hasCollisions = true
		} else {
			repoNameWithCollisions[repo.Name] = false
		}

		// GitLab projects with different names can still share a folder, it is named after the last part of Path
		if scmType != "gitlab" {
			continue
		}
		folder := repo.Path[strings.LastIndex(repo.Path, "/")+1:]
		if first, ok := firstWithFolder[folder]; !ok {
			firstWithFolder[folder] = repo
		} else if first.Path != repo.Path {
			repoNameWithCollisions[first.Name] = true
			repoNameWithCollisions[repo.Name] = true
			hasCollisions = true
		}
	}

	return repoNameWithCollisions, hasCollisions
}

// userCloneHasManyOwners reports whether a user clone can list repos from several owners. Starred repos can too, but
// their folders always include the owner, see initialRepoSlug.
func userCloneHasManyOwners() bool {
	if os.Getenv("GHORG_CLONE_TYPE") != "user" {
		return false
	}

	switch os.Getenv("GHORG_SCM_TYPE") {
	case "github":
		option := os.Getenv("GHORG_GITHUB_USER_OPTION")
		return option == "all" || option == "member"
	case "bitbucket":
		// Bitbucket Server lists every repo the user can see, Bitbucket Cloud only those of one workspace
		return os.Getenv("GHORG_SCM_BASE_URL") != ""
	}
	return false
}

// ownerNameCollisions is hasRepoNameCollisions for repos from several owners. It compares the last part of Path, which
// names the folder, because Bitbucket Server repos with different names can have the same slug.
func ownerNameCollisions(repos []scm.Repo) (map[string]bool, bool) {
	repoNameWithCollisions := make(map[string]bool)
	hasCollisions := false

	if os.Getenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE") == "true" {
		return repoNameWithCollisions, false
	}

	firstWithFolder := make(map[string]scm.Repo)
	for _, repo := range repos {
		if repo.IsWiki {
			continue
		}

		folder := repo.Path[strings.LastIndex(repo.Path, "/")+1:]
		first, ok := firstWithFolder[folder]
		if !ok {
			firstWithFolder[folder] = repo
		} else if first.Path != repo.Path {
			repoNameWithCollisions[first.Name] = true
			repoNameWithCollisions[repo.Name] = true
			hasCollisions = true
		}
	}

	return repoNameWithCollisions, hasCollisions
}

func printDryRun(gitter git.Gitter, repos []scm.Repo, remoteRepos []scm.Repo) {
	for _, repo := range repos {
		colorlog.PrintSubtleInfo(repo.URL)
	}
	count := len(repos)
	colorlog.PrintSuccess(fmt.Sprintf("%v repos to be cloned into: %s", count, outputDirAbsolutePath))

	if shouldPreviewProtectLocal() {
		_ = previewProtectLocal(gitter, repos)
	}

	if os.Getenv("GHORG_PRUNE") == "true" {

		if stat, err := os.Stat(outputDirAbsolutePath); err == nil && stat.IsDir() {
			// We check that the clone path exists, otherwise there would definitely be no pruning
			// to do.
			colorlog.PrintInfo("\nScanning for local clones that have been removed on remote...")

			// Keep the same paths the real prune does: where this run clones each repo, and where
			// every repo still on the remote would go. These differ when a filter changes which
			// GitLab repos collide on name.
			var hostPaths []string
			for _, repo := range append(resolveHostPaths(repos), resolveHostPaths(remoteRepos)...) {
				hostPaths = append(hostPaths, repo.HostPath)
			}

			repositories, err := findPrunableRepos(hostPaths)
			if err != nil {
				log.Fatal(err)
			}

			processor := NewRepositoryProcessor(gitter)
			eligibleForPrune := 0
			for _, repository := range repositories {
				if reason := protectedFromPrune(processor, filepath.Join(outputDirAbsolutePath, repository)); reason != "" {
					colorlog.PrintSubtleInfo(fmt.Sprintf("Would skip pruning %s: %s (--protect-local)", repository, reason))
					continue
				}
				eligibleForPrune++
				colorlog.PrintSubtleInfo(fmt.Sprintf("%s not found in remote.", repository))
			}
			colorlog.PrintSuccess(fmt.Sprintf("Local clones eligible for pruning: %d", eligibleForPrune))
		}
	}
}

// shouldPreviewProtectLocal reports whether the dry-run should inspect local
// repositories for uncommitted changes or unpushed commits. This mirrors the
// non-dry-run check in handleExistingRepository: protect-local only applies to
// standard pull mode (backup and no-clean modes are already safe).
func shouldPreviewProtectLocal() bool {
	if os.Getenv("GHORG_PROTECT_LOCAL") != "true" {
		return false
	}
	if os.Getenv("GHORG_BACKUP") == "true" || os.Getenv("GHORG_NO_CLEAN") == "true" {
		return false
	}
	return true
}

// previewProtectLocal walks the clone targets, resolves each one's HostPath the
// same way the real clone does (via RepositoryProcessor), and for any target
// that already exists locally reports whether it would be skipped due to local
// changes. Output matches the real-run "Skipping ..." line but uses
// "Would skip ..." to make the dry-run semantics clear. Returns the number of
// repos that would be skipped so callers (including tests) can inspect the
// result without parsing stdout.
func previewProtectLocal(gitter git.Gitter, repos []scm.Repo) int {
	if len(repos) == 0 {
		return 0
	}

	colorlog.PrintInfo("\nScanning for local changes that would be protected by --protect-local...")

	processor := NewRepositoryProcessor(gitter)

	protectedCount := 0
	for _, repo := range resolveHostPaths(repos) {
		if !repoExistsLocally(repo) {
			continue
		}

		hasChanges, reason, err := processor.hasLocalChanges(&repo)
		if err != nil {
			colorlog.PrintInfo(fmt.Sprintf("Could not check for local changes on %s: %v", repo.Name, err))
			continue
		}
		if hasChanges {
			protectedCount++
			colorlog.PrintSubtleInfo(fmt.Sprintf("Would skip %s: %s (--protect-local)", repo.URL, reason))
		}
	}

	colorlog.PrintSuccess(fmt.Sprintf("Repos that would be skipped due to --protect-local: %d", protectedCount))
	return protectedCount
}

// resolveHostPaths returns a copy of repos with HostPath set to where the clone step puts
// each one (via RepositoryProcessor), for the dry run, which never runs the clone step.
func resolveHostPaths(repos []scm.Repo) []scm.Repo {
	repoNameWithCollisions, hasCollisions := hasRepoNameCollisions(repos)
	processor := NewRepositoryProcessor(nil)

	resolved := make([]scm.Repo, len(repos))
	for i, repo := range repos {
		repoSlug := initialRepoSlug(repo)
		if repo.Path != "" && os.Getenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE") == "true" {
			repoSlug = repo.Path
		}

		finalRepoSlug := processor.handleNameCollisions(repo, repoNameWithCollisions, hasCollisions, repoSlug, i)
		repo.HostPath = processor.buildHostPath(repo, finalRepoSlug)
		resolved[i] = repo
	}
	return resolved
}

func trimCollisionFilename(filename string) string {
	maxLen := 248
	if len(filename) > maxLen {
		return filename[:strings.LastIndex(filename[:maxLen], "_")]
	}

	return filename
}

func getCloneableInventory(allRepos []scm.Repo) (int, int, int, int, int) {
	var wikis, snippets, repos, gists, total int
	for _, repo := range allRepos {
		if repo.IsGitLabSnippet {
			snippets++
		} else if repo.IsWiki {
			wikis++
		} else if repo.IsGitHubGist {
			gists++
		} else {
			repos++
		}
	}
	total = repos + snippets + wikis + gists
	return total, repos, snippets, wikis, gists
}

func isGitRepository(path string) bool {
	// For standard clones, look for a .git subdirectory.
	if stat, err := os.Stat(filepath.Join(path, ".git")); err == nil && stat.IsDir() {
		return true
	}

	// For bare/mirror clones, use Git itself to check that exact path.
	cmd := exec.Command("git", "--git-dir="+path, "rev-parse", "--is-bare-repository")
	output, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(output)) == "true"
}

func getRelativePathRepositories(root string) ([]string, error) {
	var relativePaths []string
	err := filepath.WalkDir(root, func(path string, file fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != outputDirAbsolutePath && file.IsDir() && isGitRepository(path) {
			rel, err := filepath.Rel(outputDirAbsolutePath, path)
			if err != nil {
				return err
			}
			relativePaths = append(relativePaths, rel)
			// Prune whole clones, not repositories nested within their contents.
			return filepath.SkipDir
		}
		return nil
	})
	return relativePaths, err
}

// CloneAllRepos clones all repos
func CloneAllRepos(git git.Gitter, cloneTargets []scm.Repo) {
	// Initialize filter and apply all filtering
	filter := NewRepositoryFilter()
	// Prune keeps the clone of every repo still on the remote, including the
	// ones a filter (--match-prefix, ghorgignore...) leaves out of this run.
	// Filters the SCM clients apply (--topics, --skip-archived, --skip-forks) run
	// before this, so prune still removes the repos they leave out.
	remoteTargets := append([]scm.Repo(nil), cloneTargets...)
	// Filters report in cloneInfos, such as a --target-repos-path name with no repo
	cloneInfos = nil
	cloneTargets = filter.ApplyAllFilters(cloneTargets)

	totalResourcesToClone, reposToCloneCount, snippetToCloneCount, wikisToCloneCount, gistsToCloneCount := getCloneableInventory(cloneTargets)

	if os.Getenv("GHORG_GITHUB_USER_GISTS") == "true" {
		colorlog.PrintInfo(fmt.Sprintf("%v gists found for %v\n", gistsToCloneCount, targetCloneSource))
	} else if os.Getenv("GHORG_CLONE_WIKI") == "true" && os.Getenv("GHORG_CLONE_SNIPPETS") == "true" {
		m := fmt.Sprintf("%v resources to clone found in %v, %v repos, %v snippets, and %v wikis\n", totalResourcesToClone, targetCloneSource, reposToCloneCount, snippetToCloneCount, wikisToCloneCount)
		colorlog.PrintInfo(m)
	} else if os.Getenv("GHORG_CLONE_WIKI") == "true" {
		m := fmt.Sprintf("%v resources to clone found in %v, %v repos and %v wikis\n", totalResourcesToClone, targetCloneSource, reposToCloneCount, wikisToCloneCount)
		colorlog.PrintInfo(m)
	} else if os.Getenv("GHORG_CLONE_SNIPPETS") == "true" {
		m := fmt.Sprintf("%v resources to clone found in %v, %v repos and %v snippets\n", totalResourcesToClone, targetCloneSource, reposToCloneCount, snippetToCloneCount)
		colorlog.PrintInfo(m)
	} else {
		colorlog.PrintInfo(strconv.Itoa(reposToCloneCount) + " repos found in " + targetCloneSource + "\n")
	}

	// Show concurrency adjustment message if it was auto-adjusted
	if os.Getenv("GHORG_CONCURRENCY_AUTO_ADJUSTED") == "true" {
		if delaySeconds, hasDelay := getCloneDelaySeconds(); hasDelay {
			colorlog.PrintInfo(fmt.Sprintf("GHORG_CLONE_DELAY_SECONDS is set to %d seconds. Automatically setting GHORG_CONCURRENCY to 1 for predictable rate limiting.", delaySeconds))
		}
		// Clear the tracking variable
		_ = os.Unsetenv("GHORG_CONCURRENCY_AUTO_ADJUSTED")
	}

	if os.Getenv("GHORG_DRY_RUN") == "true" {
		printDryRun(git, cloneTargets, remoteTargets)
		return
	}

	createDirIfNotExist()

	// check for duplicate names will cause issues for some clone types on gitlab
	repoNameWithCollisions, hasCollisions := hasRepoNameCollisions(cloneTargets)

	l, err := strconv.Atoi(os.Getenv("GHORG_CONCURRENCY"))
	if err != nil {
		log.Fatal("Could not determine GHORG_CONCURRENCY")
	}

	limit := limiter.NewConcurrencyLimiter(l)

	// Initialize repository processor
	processor := NewRepositoryProcessor(git)

	for i := range cloneTargets {
		repo := cloneTargets[i]

		repoSlug := initialRepoSlug(repo)

		_, _ = limit.Execute(func() {
			if repo.Path != "" && os.Getenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE") == "true" {
				repoSlug = repo.Path
			}

			processor.ProcessRepository(&repo, repoNameWithCollisions, hasCollisions, repoSlug, i)
		})

	}

	_ = limit.WaitAndClose()

	// Calculate total duration from command start (including SCM API calls) and set it on the processor
	totalDuration := time.Since(commandStartTime)
	totalDurationSeconds := int(totalDuration.Seconds() + 0.5) // Round to nearest second
	processor.SetTotalDuration(totalDurationSeconds)

	// Get statistics and untouched repos from processor
	stats := processor.GetStats()
	untouchedReposToPrune := processor.GetUntouchedRepos()
	var untouchedPrunes int
	// The local clones deleted by --prune-untouched and --prune, for the GHORG_REPORT_FILE
	var pruneResults []RepoResult

	if os.Getenv("GHORG_PRUNE_UNTOUCHED") == "true" && len(untouchedReposToPrune) > 0 {
		if os.Getenv("GHORG_PRUNE_UNTOUCHED_NO_CONFIRM") != "true" {
			colorlog.PrintSuccess(fmt.Sprintf("PLEASE CONFIRM: The following %d untouched repositories will be deleted. Press enter to confirm: ", len(untouchedReposToPrune)))
			for _, repoPath := range untouchedReposToPrune {
				colorlog.PrintInfo(fmt.Sprintf("- %s", repoPath))
			}
			_, _ = fmt.Scanln()
		}

		for _, repoPath := range untouchedReposToPrune {
			err := os.RemoveAll(repoPath)
			pruneResults = append(pruneResults, prunedRepoResult(repoPath, err))
			if err != nil {
				colorlog.PrintError(fmt.Sprintf("Failed to prune repository at %s: %v", repoPath, err))
			} else {
				untouchedPrunes++
				colorlog.PrintSuccess(fmt.Sprintf("Successfully deleted %s", repoPath))
			}
		}
	}

	// Update global error/info arrays for backward compatibility
	cloneInfos = append(cloneInfos, stats.CloneInfos...)
	cloneErrors = stats.CloneErrors

	printRemainingMessages()
	printCloneStatsMessage(stats.CloneCount, stats.PulledCount, stats.UpdateRemoteCount, stats.NewCommits, untouchedPrunes, stats.ProtectedCount, stats.TotalDurationSeconds)

	if hasCollisions {
		fmt.Println("")
		colorlog.PrintInfo("ATTENTION: ghorg detected collisions in repo names from the groups or projects that were cloned. This occurs when one or more groups or projects share common repo names trying to be cloned to the same directory. The repos that would have collisions were renamed with the group/subgroup or project appended.")
		if os.Getenv("GHORG_DEBUG") != "" {
			fmt.Println("")
			colorlog.PrintInfo("Collisions Occured in the following repos...")
			for repoName, collision := range repoNameWithCollisions {
				if collision {
					colorlog.PrintInfo("- " + repoName)
				}
			}
		}
	}

	var pruneCount int
	cloneInfosCount := len(cloneInfos)
	cloneErrorsCount := len(stats.CloneErrors)
	allReposToCloneCount := len(cloneTargets)
	// Now, clean up local repos that don't exist in remote, if prune flag is set
	if os.Getenv("GHORG_PRUNE") == "true" {
		keep := processor.GetHostPaths()
		for _, repo := range resolveHostPaths(remoteTargets) {
			keep = append(keep, repo.HostPath)
		}
		pruned := pruneRepos(git, keep)
		pruneCount = len(pruned)
		for _, repoPath := range pruned {
			pruneResults = append(pruneResults, prunedRepoResult(repoPath, nil))
		}
	}

	if os.Getenv("GHORG_QUIET") != "true" {
		if os.Getenv("GHORG_NO_DIR_SIZE") == "false" {
			printFinishedWithDirSize()
		} else {
			colorlog.PrintSuccess(fmt.Sprintf("\nFinished! %s", outputDirAbsolutePath))
		}
	}

	if reportPath := os.Getenv("GHORG_REPORT_FILE"); reportPath != "" {
		report := newCloneReport(append(processor.GetResults(), pruneResults...), commandStartTime, time.Now())
		if err := writeCloneReport(reportPath, report); err != nil {
			// A pipeline that reads the report needs to know it is missing, so this fails the run like a clone issue
			colorlog.PrintError(fmt.Sprintf("Could not write GHORG_REPORT_FILE %s: %v", reportPath, err))
			cloneErrorsCount++
		}
	}

	// This needs to be called after printFinishedWithDirSize()
	if os.Getenv("GHORG_STATS_ENABLED") == "true" {
		date := time.Now().Format("2006-01-02 15:04:05")
		_ = writeGhorgStats(date, allReposToCloneCount, stats.CloneCount, stats.PulledCount, cloneInfosCount, cloneErrorsCount, stats.UpdateRemoteCount, stats.NewCommits, pruneCount, stats.TotalDurationSeconds, hasCollisions)
	}

	// Flush pprof profiles here because the os.Exit calls below skip the
	// deferred stopProfiling in cloneFunc
	stopProfiling()

	if os.Getenv("GHORG_DONT_EXIT_UNDER_TEST") != "true" {
		if os.Getenv("GHORG_EXIT_CODE_ON_CLONE_INFOS") != "0" && cloneInfosCount > 0 {
			exitCode, err := strconv.Atoi(os.Getenv("GHORG_EXIT_CODE_ON_CLONE_INFOS"))
			if err != nil {
				colorlog.PrintError("Could not convert GHORG_EXIT_CODE_ON_CLONE_INFOS from string to integer")
				os.Exit(1)
			}

			os.Exit(exitCode)
		}
	}

	if os.Getenv("GHORG_DONT_EXIT_UNDER_TEST") != "true" {
		if cloneErrorsCount > 0 {
			exitCode, err := strconv.Atoi(os.Getenv("GHORG_EXIT_CODE_ON_CLONE_ISSUES"))
			if err != nil {
				colorlog.PrintError("Could not convert GHORG_EXIT_CODE_ON_CLONE_ISSUES from string to integer")
				os.Exit(1)
			}
			os.Exit(exitCode)
		}
	}

}

func getGhorgStatsFilePath() string {
	var statsFilePath string
	absolutePath := os.Getenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO")
	if os.Getenv("GHORG_PRESERVE_SCM_HOSTNAME") == "true" {
		originalAbsolutePath := os.Getenv("GHORG_ORIGINAL_ABSOLUTE_PATH_TO_CLONE_TO")
		statsFilePath = filepath.Join(originalAbsolutePath, "_ghorg_stats.csv")
	} else {
		statsFilePath = filepath.Join(absolutePath, "_ghorg_stats.csv")
	}

	return statsFilePath
}

func writeGhorgStats(date string, allReposToCloneCount, cloneCount, pulledCount, cloneInfosCount, cloneErrorsCount, updateRemoteCount, newCommits, pruneCount, totalDurationSeconds int, hasCollisions bool) error {

	statsFilePath := getGhorgStatsFilePath()
	fileExists := true

	if _, err := os.Stat(statsFilePath); os.IsNotExist(err) {
		fileExists = false
	}

	header := "datetime,clonePath,scm,cloneType,cloneTarget,totalCount,newClonesCount,existingResourcesPulledCount,dirSizeInMB,newCommits,cloneInfosCount,cloneErrorsCount,updateRemoteCount,pruneCount,hasCollisions,ghorgignore,ghorgonly,totalDurationSeconds,ghorgVersion\n"

	var file *os.File
	var err error

	if fileExists {
		// Read the existing header
		existingHeader, err := readFirstLine(statsFilePath)
		if err != nil {
			colorlog.PrintError(fmt.Sprintf("Error reading header from stats file: %v", err))
			return err
		}

		// Check if the existing header is different from the new header, need to add a newline
		if existingHeader+"\n" != header {
			hashedHeader := fmt.Sprintf("%x", sha256.Sum256([]byte(header)))
			newHeaderFilePath := filepath.Join(os.Getenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO"), fmt.Sprintf("ghorg_stats_new_header_%s.csv", hashedHeader))
			// Create a new file with the new header, or append to the one an earlier run created
			_, statErr := os.Stat(newHeaderFilePath)
			file, err = os.OpenFile(newHeaderFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
			if err != nil {
				colorlog.PrintError(fmt.Sprintf("Error creating new header stats file: %v", err))
				return err
			}
			if os.IsNotExist(statErr) {
				if _, err := file.WriteString(header); err != nil {
					colorlog.PrintError(fmt.Sprintf("Error writing new header to GHORG_STATS file: %v", err))
					return err
				}
			}
		} else {
			// Open the existing file in append mode
			file, err = os.OpenFile(statsFilePath, os.O_APPEND|os.O_WRONLY, 0644)
			if err != nil {
				colorlog.PrintError(fmt.Sprintf("Error opening stats file for appending: %v", err))
				return err
			}
		}
	} else {
		// Create the file and write the header
		file, err = os.OpenFile(statsFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			colorlog.PrintError(fmt.Sprintf("Error creating stats file: %v", err))
			return err
		}
		if _, err := file.WriteString(header); err != nil {
			colorlog.PrintError(fmt.Sprintf("Error writing header to GHORG_STATS file: %v", err))
			return err
		}
	}
	defer func() { _ = file.Close() }()

	data := fmt.Sprintf("%v,%v,%v,%v,%v,%v,%v,%v,%.2f,%v,%v,%v,%v,%v,%v,%v,%v,%v,%v\n",
		date,
		outputDirAbsolutePath,
		os.Getenv("GHORG_SCM_TYPE"),
		os.Getenv("GHORG_CLONE_TYPE"),
		targetCloneSource,
		allReposToCloneCount,
		cloneCount,
		pulledCount,
		cachedDirSizeMB,
		newCommits,
		cloneInfosCount,
		cloneErrorsCount,
		updateRemoteCount,
		pruneCount,
		hasCollisions,
		configs.GhorgIgnoreDetected(),
		configs.GhorgOnlyDetected(),
		totalDurationSeconds,
		GetVersion())
	if _, err := file.WriteString(data); err != nil {
		colorlog.PrintError(fmt.Sprintf("Error writing data to GHORG_STATS file: %v", err))
		return err
	}

	return nil
}

func readFirstLine(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	if scanner.Scan() {
		return scanner.Text(), nil
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}

	return "", nil
}

func printFinishedWithDirSize() {
	dirSizeMB, err := getCachedOrCalculatedOutputDirSizeInMb()
	if err != nil {
		if os.Getenv("GHORG_DEBUG") == "true" {
			colorlog.PrintError(fmt.Sprintf("Error calculating directory size: %v", err))
		}
		colorlog.PrintSuccess(fmt.Sprintf("\nFinished! %s", outputDirAbsolutePath))
		return
	}

	if dirSizeMB > 1000 {
		dirSizeGB := dirSizeMB / 1000
		colorlog.PrintSuccess(fmt.Sprintf("\nFinished! %s (Size: %.2f GB)", outputDirAbsolutePath, dirSizeGB))
	} else {
		colorlog.PrintSuccess(fmt.Sprintf("\nFinished! %s (Size: %.2f MB)", outputDirAbsolutePath, dirSizeMB))
	}
}

func getCachedOrCalculatedOutputDirSizeInMb() (float64, error) {
	if !isDirSizeCached {
		dirSizeMB, err := utils.CalculateDirSizeInMb(outputDirAbsolutePath)
		if err != nil {
			return 0, err
		}
		cachedDirSizeMB = dirSizeMB
		isDirSizeCached = true
	}
	return cachedDirSizeMB, nil
}

func filterByTargetReposPath(cloneTargets []scm.Repo) []scm.Repo {

	_, err := os.Stat(os.Getenv("GHORG_TARGET_REPOS_PATH"))

	if err != nil {
		colorlog.PrintErrorAndExit(fmt.Sprintf("Error finding your GHORG_TARGET_REPOS_PATH file, error: %v", err))
	}

	if !os.IsNotExist(err) {
		// Open the file parse each line and remove cloneTargets containing
		toTarget, err := readTargetReposFile()
		if err != nil {
			colorlog.PrintErrorAndExit(fmt.Sprintf("Error parsing your GHORG_TARGET_REPOS_PATH file, error: %v", err))
		}

		colorlog.PrintInfo("Using GHORG_TARGET_REPOS_PATH, filtering repos down...")

		filteredCloneTargets := []scm.Repo{}
		var flag bool

		targetRepoSeenOnOrg := make(map[string]bool)

		for _, cloneTarget := range cloneTargets {
			flag = false
			for _, targetRepo := range toTarget {
				if _, ok := targetRepoSeenOnOrg[targetRepo]; !ok {
					targetRepoSeenOnOrg[targetRepo] = false
				}
				clonedRepoName := strings.TrimSuffix(filepath.Base(cloneTarget.URL), ".git")
				if strings.EqualFold(clonedRepoName, targetRepo) {
					flag = true
					targetRepoSeenOnOrg[targetRepo] = true
				}

				if os.Getenv("GHORG_CLONE_WIKI") == "true" {
					targetRepoWiki := targetRepo + ".wiki"
					if strings.EqualFold(targetRepoWiki, clonedRepoName) {
						flag = true
						targetRepoSeenOnOrg[targetRepo] = true
					}
				}

				if os.Getenv("GHORG_CLONE_SNIPPETS") == "true" {
					if cloneTarget.IsGitLabSnippet {
						targetSnippetOriginalRepo := strings.TrimSuffix(filepath.Base(cloneTarget.GitLabSnippetInfo.URLOfRepo), ".git")
						if strings.EqualFold(targetSnippetOriginalRepo, targetRepo) {
							flag = true
							targetRepoSeenOnOrg[targetRepo] = true
						}
					}
				}
			}

			if flag {
				filteredCloneTargets = append(filteredCloneTargets, cloneTarget)
			}
		}

		// Print all the repos in the file that were not in the org so users know the entry is not being cloned
		for targetRepo, seen := range targetRepoSeenOnOrg {
			if !seen {
				cloneInfos = append(cloneInfos, fmt.Sprintf("Target in GHORG_TARGET_REPOS_PATH was not found in the org, repo: %v", targetRepo))
			}
		}

		cloneTargets = filteredCloneTargets

	}

	return cloneTargets
}

// findPrunableRepos returns the local clones, relative to outputDirAbsolutePath, that are not
// at any of hostPaths. hostPaths must be the paths the clone step uses for the remote's repos,
// so a clone is matched on where ghorg put it rather than on a guess from the repo's name.
func findPrunableRepos(hostPaths []string) ([]string, error) {
	onRemote := make(map[string]bool, len(hostPaths))
	for _, hostPath := range hostPaths {
		onRemote[filepath.Clean(hostPath)] = true
		// A clone on the other side of _ghorg_archive is still on the remote. A run moves it to hostPath, except
		// when a filter leaves its repo out of the run, and the dry run never moves it.
		if other := otherArchivePath(hostPath); other != "" {
			onRemote[other] = true
		}
	}

	repositories, err := getRelativePathRepositories(outputDirAbsolutePath)
	if err != nil {
		return nil, err
	}

	var prunable []string
	for _, repository := range repositories {
		if !onRemote[filepath.Join(outputDirAbsolutePath, repository)] {
			prunable = append(prunable, repository)
		}
	}
	return prunable, nil
}

// protectedFromPrune returns why --protect-local keeps the clone at clonePath from being pruned,
// or "" if it can be pruned. A clone that cannot be checked is kept, since it might hold local work.
func protectedFromPrune(processor *RepositoryProcessor, clonePath string) string {
	if os.Getenv("GHORG_PROTECT_LOCAL") != "true" {
		return ""
	}

	// Bare clones (--backup) have no work tree, so they have no local changes to lose
	if _, err := os.Stat(filepath.Join(clonePath, ".git")); os.IsNotExist(err) {
		return ""
	}

	hasChanges, reason, err := processor.hasLocalWork(&scm.Repo{HostPath: clonePath})
	if err != nil {
		return fmt.Sprintf("could not check for local changes: %v", err)
	}
	if hasChanges {
		return reason
	}
	return ""
}

// pruneRepos deletes the local clones that are not in hostPaths and returns the absolute paths it deleted
func pruneRepos(gitter git.Gitter, hostPaths []string) []string {
	var pruned []string
	colorlog.PrintInfo("\nScanning for local clones that have been removed on remote...")

	repositories, err := findPrunableRepos(hostPaths)
	if err != nil {
		log.Fatal(err)
	}

	processor := NewRepositoryProcessor(gitter)

	// The first time around, we set userAgreesToDelete to true, otherwise we'd immediately
	// break out of the loop.
	userAgreesToDelete := true
	pruneNoConfirm := os.Getenv("GHORG_PRUNE_NO_CONFIRM") == "true"
	for _, repository := range repositories {
		absolutePathToDelete := filepath.Join(outputDirAbsolutePath, repository)

		// Safeguard: Ensure the path is within the expected base directory
		if !strings.HasPrefix(absolutePathToDelete, outputDirAbsolutePath) {
			colorlog.PrintErrorAndExit(fmt.Sprintf("DANGEROUS ACTION DETECTED! Preventing deletion of %s as it is outside the base directory this deletion is not expected, exiting.", absolutePathToDelete))
		}

		// We check userAgreesToDelete here, so that if the user says "No" at any time, we stop
		// trying to prune things altogether.
		if userAgreesToDelete {
			if reason := protectedFromPrune(processor, absolutePathToDelete); reason != "" {
				colorlog.PrintInfo(fmt.Sprintf("Skipping prune of %s: %s (--protect-local)", absolutePathToDelete, reason))
				continue
			}

			// If the user specified --prune-no-confirm, we needn't prompt interactively.
			userAgreesToDelete = pruneNoConfirm || interactiveYesNoPrompt(
				fmt.Sprintf("%s was not found in remote.  Do you want to prune it? %s", repository, absolutePathToDelete))
			if userAgreesToDelete {
				colorlog.PrintSubtleInfo(
					fmt.Sprintf("Deleting %s", absolutePathToDelete))
				err = os.RemoveAll(absolutePathToDelete)
				if err != nil {
					log.Fatal(err)
				}
				pruned = append(pruned, absolutePathToDelete)
			} else {
				colorlog.PrintError("Pruning cancelled.  No more prunes will be considered.")
			}
		}
	}

	return pruned
}

// formatDurationText formats duration in seconds to a human-readable string
func formatDurationText(durationSeconds int) string {
	if durationSeconds >= 60 {
		minutes := durationSeconds / 60
		seconds := durationSeconds % 60
		if seconds > 0 {
			return fmt.Sprintf(" (completed in %dm%ds)", minutes, seconds)
		} else {
			return fmt.Sprintf(" (completed in %dm)", minutes)
		}
	} else {
		return fmt.Sprintf(" (completed in %ds)", durationSeconds)
	}
}

func printCloneStatsMessage(cloneCount, pulledCount, updateRemoteCount, newCommits, untouchedPrunes, protectedCount, durationSeconds int) {
	durationText := formatDurationText(durationSeconds)

	if updateRemoteCount > 0 {
		if protectedCount > 0 {
			colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v, total new commits: %v, remotes updated: %v, protected: %v%s", cloneCount, pulledCount, newCommits, updateRemoteCount, protectedCount, durationText))
		} else {
			colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v, total new commits: %v, remotes updated: %v%s", cloneCount, pulledCount, newCommits, updateRemoteCount, durationText))
		}
		return
	}

	if newCommits > 0 {
		if protectedCount > 0 {
			colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v, total new commits: %v, protected: %v%s", cloneCount, pulledCount, newCommits, protectedCount, durationText))
		} else {
			colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v, total new commits: %v%s", cloneCount, pulledCount, newCommits, durationText))
		}
		return
	}

	if untouchedPrunes > 0 {
		if protectedCount > 0 {
			colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v, total prunes: %v, protected: %v%s", cloneCount, pulledCount, untouchedPrunes, protectedCount, durationText))
		} else {
			colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v, total prunes: %v%s", cloneCount, pulledCount, untouchedPrunes, durationText))
		}
		return
	}

	if protectedCount > 0 {
		colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v, protected: %v%s", cloneCount, pulledCount, protectedCount, durationText))
		return
	}

	colorlog.PrintSuccess(fmt.Sprintf("New clones: %v, existing resources pulled: %v%s", cloneCount, pulledCount, durationText))
}

func interactiveYesNoPrompt(prompt string) bool {
	reader := bufio.NewReader(os.Stdin)
	fmt.Print(strings.TrimSpace(prompt) + " (y/N) ")
	s, err := reader.ReadString('\n')
	if err != nil && strings.TrimSpace(s) == "" {
		// Closed stdin (e.g. redirected from /dev/null, or the clone that
		// ghorg reclone starts) cannot answer, so fall back to the default
		// "no" instead of panicking. The prompt has no trailing newline yet.
		fmt.Println()
		colorlog.PrintError("No input could be read from stdin, defaulting to no. Use --prune-no-confirm to prune in non-interactive runs such as reclone or cron.")
		return false
	}

	s = strings.TrimSpace(s)
	s = strings.ToLower(s)

	if s == "y" || s == "yes" {
		return true
	}
	return false
}

func asciiTime() {
	colorlog.PrintInfo(
		`
 +-+-+-+-+ +-+-+ +-+-+-+-+-+
 |T|I|M|E| |T|O| |G|H|O|R|G|
 +-+-+-+-+ +-+-+ +-+-+-+-+-+
`)
}

// PrintConfigs shows the user what is set before cloning
func PrintConfigs() {
	if os.Getenv("GHORG_QUIET") == "true" {
		return
	}

	colorlog.PrintInfo("*************************************")
	colorlog.PrintInfo("* SCM           : " + os.Getenv("GHORG_SCM_TYPE"))
	colorlog.PrintInfo("* Type          : " + os.Getenv("GHORG_CLONE_TYPE"))
	colorlog.PrintInfo("* Protocol      : " + os.Getenv("GHORG_CLONE_PROTOCOL"))
	colorlog.PrintInfo("* Location      : " + os.Getenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO"))
	colorlog.PrintInfo("* Concurrency   : " + os.Getenv("GHORG_CONCURRENCY"))
	if delaySeconds, hasDelay := getCloneDelaySeconds(); hasDelay {
		colorlog.PrintInfo("* Clone Delay   : " + strconv.Itoa(delaySeconds) + " seconds")
	}

	if os.Getenv("GHORG_BRANCH") != "" {
		colorlog.PrintInfo("* Branch        : " + getGhorgBranch())
	}
	if os.Getenv("GHORG_SCM_BASE_URL") != "" {
		colorlog.PrintInfo("* Base URL      : " + os.Getenv("GHORG_SCM_BASE_URL"))
	}
	if os.Getenv("GHORG_SKIP_ARCHIVED") == "true" {
		colorlog.PrintInfo("* Skip Archived : " + os.Getenv("GHORG_SKIP_ARCHIVED"))
	}
	if os.Getenv("GHORG_OUTPUT_DIR_ARCHIVED") == "true" {
		colorlog.PrintInfo("* Archive Dir   : _ghorg_archive")
	}
	if os.Getenv("GHORG_SKIP_FORKS") == "true" {
		colorlog.PrintInfo("* Skip Forks    : " + os.Getenv("GHORG_SKIP_FORKS"))
	}
	if os.Getenv("GHORG_BACKUP") == "true" {
		colorlog.PrintInfo("* Backup        : " + os.Getenv("GHORG_BACKUP"))
	}
	if os.Getenv("GHORG_CLONE_WIKI") == "true" {
		colorlog.PrintInfo("* Wikis         : " + os.Getenv("GHORG_CLONE_WIKI"))
	}
	if os.Getenv("GHORG_CLONE_SNIPPETS") == "true" {
		colorlog.PrintInfo("* Snippets      : " + os.Getenv("GHORG_CLONE_SNIPPETS"))
	}
	if os.Getenv("GHORG_GITHUB_USER_GISTS") == "true" {
		colorlog.PrintInfo("* Gists         : " + os.Getenv("GHORG_GITHUB_USER_GISTS"))
	}
	if strings.EqualFold(os.Getenv("GHORG_SCM_TYPE"), "github") {
		if ghList := strings.TrimSpace(os.Getenv("GHORG_GITHUB_REPO_LIST_CONCURRENCY")); ghList != "" {
			colorlog.PrintInfo("* Concurrency   : " + ghList + " max concurrent API pages")
		}
	}
	if configs.GhorgIgnoreDetected() {
		colorlog.PrintInfo("* Ghorgignore   : " + configs.GhorgIgnoreLocation())
	}
	if configs.GhorgOnlyDetected() {
		colorlog.PrintInfo("* Ghorgonly     : " + configs.GhorgOnlyLocation())
	}
	if os.Getenv("GHORG_TARGET_REPOS_PATH") != "" {
		colorlog.PrintInfo("* Target Repos  : " + os.Getenv("GHORG_TARGET_REPOS_PATH"))
	}
	if os.Getenv("GHORG_REPO_FILTER_HOOK") != "" {
		colorlog.PrintInfo("* Filter Hook   : " + os.Getenv("GHORG_REPO_FILTER_HOOK"))
		if os.Getenv("GHORG_INCLUDE_SCM_DATA") == "true" {
			colorlog.PrintInfo("* SCM Data      : true")
		}
	}
	if os.Getenv("GHORG_MATCH_REGEX") != "" {
		colorlog.PrintInfo("* Regex Match   : " + os.Getenv("GHORG_MATCH_REGEX"))
	}
	if os.Getenv("GHORG_EXCLUDE_MATCH_REGEX") != "" {
		colorlog.PrintInfo("* Exclude Regex : " + os.Getenv("GHORG_EXCLUDE_MATCH_REGEX"))
	}
	if os.Getenv("GHORG_MATCH_PREFIX") != "" {
		colorlog.PrintInfo("* Prefix Match  : " + os.Getenv("GHORG_MATCH_PREFIX"))
	}
	if os.Getenv("GHORG_EXCLUDE_MATCH_PREFIX") != "" {
		colorlog.PrintInfo("* Exclude Prefix: " + os.Getenv("GHORG_EXCLUDE_MATCH_PREFIX"))
	}
	if os.Getenv("GHORG_GITLAB_GROUP_MATCH_REGEX") != "" {
		colorlog.PrintInfo("* GL Grp Match  : " + os.Getenv("GHORG_GITLAB_GROUP_MATCH_REGEX"))
	}
	if os.Getenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX") != "" {
		colorlog.PrintInfo("* GL Grp Exclude: " + os.Getenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX"))
	}
	if os.Getenv("GHORG_GITLAB_INCLUDE_SHARED_PROJECTS") == "false" {
		colorlog.PrintInfo("* GL Shared Proj: skipped")
	}
	if os.Getenv("GHORG_INCLUDE_SUBMODULES") == "true" {
		colorlog.PrintInfo("* Submodules    : " + os.Getenv("GHORG_INCLUDE_SUBMODULES"))
	}
	if os.Getenv("GHORG_GIT_FILTER") != "" {
		colorlog.PrintInfo("* Git --filter= : " + os.Getenv("GHORG_GIT_FILTER"))
	}
	if os.Getenv("GHORG_OUTPUT_DIR") != "" {
		colorlog.PrintInfo("* Output Dir    : " + outputDirName)
	}
	if os.Getenv("GHORG_NO_CLEAN") == "true" {
		colorlog.PrintInfo("* No Clean      : " + "true")
	}
	if os.Getenv("GHORG_PROTECT_LOCAL") == "true" {
		colorlog.PrintInfo("* Protect Local : " + "true")
	}
	if os.Getenv("GHORG_PRUNE") == "true" {
		noConfirmText := ""
		if os.Getenv("GHORG_PRUNE_NO_CONFIRM") == "true" {
			noConfirmText = " (skipping confirmation)"
		}
		colorlog.PrintInfo("* Prune         : " + "true" + noConfirmText)
	}
	if os.Getenv("GHORG_FETCH_ALL") == "true" {
		colorlog.PrintInfo("* Fetch All     : " + "true")
	}
	if os.Getenv("GHORG_FETCH_GIT_LFS") == "true" {
		colorlog.PrintInfo("* Fetch Git LFS : " + "true")
	}
	if os.Getenv("GHORG_FETCH_PRUNE") == "true" {
		colorlog.PrintInfo("* Fetch Prune   : " + "true")
	}
	if os.Getenv("GHORG_DRY_RUN") == "true" {
		colorlog.PrintInfo("* Dry Run       : " + "true")
	}

	if os.Getenv("GHORG_RECLONE_PATH") != "" && os.Getenv("GHORG_RECLONE_RUNNING") == "true" {
		colorlog.PrintInfo("* Reclone Conf  : " + os.Getenv("GHORG_RECLONE_PATH"))
	}

	if os.Getenv("GHORG_PRESERVE_DIRECTORY_STRUCTURE") == "true" {
		colorlog.PrintInfo("* Preserve Dir  : " + "true")
	}

	if os.Getenv("GHORG_GITHUB_APP_PEM_PATH") != "" {
		colorlog.PrintInfo("* GH App Auth   : " + "true")
	}

	if os.Getenv("GHORG_CLONE_DEPTH") != "" {
		colorlog.PrintInfo("* Clone Depth   : " + os.Getenv("GHORG_CLONE_DEPTH"))
	}
	colorlog.PrintInfo("* Config Used   : " + os.Getenv("GHORG_CONFIG"))
	if os.Getenv("GHORG_STATS_ENABLED") == "true" {
		colorlog.PrintInfo("* Stats Enabled : " + os.Getenv("GHORG_STATS_ENABLED"))
	}
	if os.Getenv("GHORG_REPORT_FILE") != "" {
		colorlog.PrintInfo("* Report File   : " + os.Getenv("GHORG_REPORT_FILE"))
	}
	colorlog.PrintInfo("* Ghorg version : " + GetVersion())

	colorlog.PrintInfo("*************************************")
}

func getGhorgBranch() string {
	if os.Getenv("GHORG_BRANCH") == "" {
		return "default branch"
	}

	return os.Getenv("GHORG_BRANCH")
}

func setOuputDirAbsolutePath() {
	outputDirAbsolutePath = filepath.Join(os.Getenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO"), outputDirName)
}

func setOutputDirName(argz []string) {
	if os.Getenv("GHORG_OUTPUT_DIR") != "" {
		outputDirName = os.Getenv("GHORG_OUTPUT_DIR")
		return
	}

	outputDirName = strings.ToLower(argz[0])

	// Strip ~ prefix for sourcehut usernames to avoid shell expansion issues
	if os.Getenv("GHORG_SCM_TYPE") == "sourcehut" {
		outputDirName = strings.TrimPrefix(outputDirName, "~")
	}

	// Phorge users write a project's hashtag as #development, the # is not part of it
	if os.Getenv("GHORG_SCM_TYPE") == "phorge" {
		outputDirName = strings.TrimPrefix(outputDirName, "#")
	}

	if os.Getenv("GHORG_PRESERVE_SCM_HOSTNAME") != "true" {
		// If all-group is used set the parent folder to the name of the baseurl
		if argz[0] == "all-groups" && os.Getenv("GHORG_SCM_BASE_URL") != "" {
			u, err := url.Parse(os.Getenv("GHORG_SCM_BASE_URL"))
			if err != nil {
				colorlog.PrintError(fmt.Sprintf("Error parsing GHORG_SCM_BASE_URL, clone may be affected, error: %v", err))
			}
			outputDirName = u.Hostname()
		}

		// Phorge's counterpart of all-groups
		if os.Getenv("GHORG_SCM_TYPE") == "phorge" && argz[0] == scm.PhorgeAllReposTarget && os.Getenv("GHORG_SCM_BASE_URL") != "" {
			u, err := url.Parse(os.Getenv("GHORG_SCM_BASE_URL"))
			if err != nil {
				colorlog.PrintError(fmt.Sprintf("Error parsing GHORG_SCM_BASE_URL, clone may be affected, error: %v", err))
			}
			outputDirName = u.Hostname()
		}

		if argz[0] == "all-users" && os.Getenv("GHORG_SCM_BASE_URL") != "" {
			u, err := url.Parse(os.Getenv("GHORG_SCM_BASE_URL"))
			if err != nil {
				colorlog.PrintError(fmt.Sprintf("Error parsing GHORG_SCM_BASE_URL, clone may be affected, error: %v", err))
			}
			outputDirName = u.Hostname()
		}
	}

	// Keep starred repos apart from the user's own repos, so --prune in one never removes the other
	if os.Getenv("GHORG_SCM_TYPE") == "github" && os.Getenv("GHORG_CLONE_TYPE") == "user" && os.Getenv("GHORG_GITHUB_USER_OPTION") == "stars" {
		outputDirName = outputDirName + "_stars"
	}

	if os.Getenv("GHORG_BACKUP") == "true" {
		outputDirName = outputDirName + "_backup"
	}
}

// filter repos down based on ghorgignore if one exists
func filterByGhorgignore(cloneTargets []scm.Repo) []scm.Repo {

	_, err := os.Stat(configs.GhorgIgnoreLocation())
	if !os.IsNotExist(err) {
		// Open the file parse each line and remove cloneTargets containing
		toIgnore, err := readGhorgIgnore()
		if err != nil {
			colorlog.PrintErrorAndExit(fmt.Sprintf("Error parsing your ghorgignore, error: %v", err))
		}

		colorlog.PrintInfo("Using ghorgignore, filtering repos down...")

		filteredCloneTargets := []scm.Repo{}
		var flag bool
		for _, cloned := range cloneTargets {
			flag = false
			for _, ignore := range toIgnore {
				if strings.Contains(cloned.URL, ignore) {
					flag = true
				}
			}

			if !flag {
				filteredCloneTargets = append(filteredCloneTargets, cloned)
			}
		}

		cloneTargets = filteredCloneTargets

	}

	return cloneTargets
}

func isPathSegmentSafe(seg string) bool {
	return strings.IndexByte(seg, '/') < 0 && !strings.ContainsRune(seg, filepath.Separator)
}
