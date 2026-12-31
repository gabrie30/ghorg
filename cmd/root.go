package cmd

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/gabrie30/ghorg/colorlog"
	"github.com/gabrie30/ghorg/configs"
)

var (
	protocol                     string
	path                         string
	outputDirName                string
	outputDirAbsolutePath        string
	branch                       string
	token                        string
	cloneType                    string
	scmType                      string
	bitbucketUsername            string
	bitbucketAPIEmail            string
	color                        string
	baseURL                      string
	concurrency                  string
	cloneDepth                   string
	exitCodeOnCloneInfos         string
	exitCodeOnCloneIssues        string
	outputDir                    string
	topics                       string
	gitFilter                    string
	targetCloneSource            string
	matchPrefix                  string
	excludeMatchPrefix           string
	matchRegex                   string
	excludeMatchRegex            string
	config                       string
	gitlabGroupExcludeMatchRegex string
	gitlabGroupMatchRegex        string
	ghorgIgnorePath              string
	ghorgOnlyPath                string
	targetReposPath              string
	repoFilterHook               string
	reportFile                   string
	ghorgReClonePath             string
	githubAppID                  string
	githubAppPemPath             string
	githubAppInstallationID      string
	githubUserOption             string
	githubFilterLanguage         string
	githubRepoListConcurrency    string
	cronTimerMinutes             string
	recloneServerPort            string
	cloneDelaySeconds            string
	rateLimitWaitSeconds         string
	rateLimitRetries             string
	sshHostname                  string
	includeSubmodules            bool
	skipArchived                 bool
	outputDirArchived            bool
	skipForks                    bool
	backup                       bool
	noClean                      bool
	dryRun                       bool
	includeSCMData               bool
	prune                        bool
	pruneNoConfirm               bool
	cloneWiki                    bool
	cloneSnippets                bool
	preserveDir                  bool
	insecureGitlabClient         bool
	gitlabIncludeSharedProjects  bool
	insecureGiteaClient          bool
	insecureCodebergClient       bool
	insecureBitbucketClient      bool
	insecureSourcehutClient      bool
	insecurePhorgeClient         bool
	insecureAzureDevOpsClient    bool
	fetchAll                     bool
	fetchGitLfs                  bool
	fetchPrune                   bool
	ghorgReCloneQuiet            bool
	ghorgReCloneList             bool
	ghorgReCloneEnvConfigOnly    bool
	githubTokenFromGithubApp     bool
	githubUserGists              bool
	noToken                      bool
	quietMode                    bool
	noDirSize                    bool
	ghorgStatsEnabled            bool
	ghorgPprofEnabled            bool
	ghorgTraceEnabled            bool
	ghorgPreserveScmHostname     bool
	ghorgPruneUntouched          bool
	ghorgPruneUntouchedNoConfirm bool
	protectLocal                 bool
	cloneErrors                  []string
	cloneInfos                   []string
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "ghorg",
	Short: "Ghorg is a fast way to clone multiple repos into a single directory",
	Long:  `Ghorg is a fast way to clone multiple repos into a single directory`,
	Run: func(cmd *cobra.Command, argz []string) {
		fmt.Println("For help run: ghorg clone --help")
	},
}

func getHostname() string {
	var hostname string
	baseURL := os.Getenv("GHORG_SCM_BASE_URL")
	if baseURL != "" {
		// Parse the URL to extract the hostname
		parsedURL, err := url.Parse(baseURL)
		if err != nil {
			colorlog.PrintError(fmt.Sprintf("Error parsing GHORG_SCM_BASE_URL clone may be affected, error: %v", err))
		}
		// Append the hostname to the absolute path
		hostname = parsedURL.Hostname()
	} else {
		// Use the predefined hostname based on the SCM type
		hostname = configs.GetCloudScmTypeHostnames()
	}

	return hostname
}

// updateAbsolutePathToCloneToWithHostname modifies the absolute path by appending the hostname if the user has enabled it,
// supporting the GHORG_PRESERVE_SCM_HOSTNAME feature. It checks the GHORG_PRESERVE_SCM_HOSTNAME environment variable, and if set to "true",
// it uses the hostname from GHORG_SCM_BASE_URL if available, otherwise, it defaults to a predefined hostname based on the SCM type.
func updateAbsolutePathToCloneToWithHostname() {
	// Verify if GHORG_PRESERVE_SCM_HOSTNAME is set to "true"
	if os.Getenv("GHORG_PRESERVE_SCM_HOSTNAME") == "true" {
		// Retrieve the hostname from the environment variable
		hostname := getHostname()
		absolutePath := os.Getenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO")
		_ = os.Setenv("GHORG_ORIGINAL_ABSOLUTE_PATH_TO_CLONE_TO", absolutePath)
		absolutePath = filepath.Join(absolutePath, hostname)
		_ = os.Setenv("GHORG_ABSOLUTE_PATH_TO_CLONE_TO", configs.EnsureTrailingSlashOnFilePath(absolutePath))
	}
}

// reads in configuration file and updates anything not set to default
func getOrSetDefaults(envVar string) {
	if envVar == "GHORG_COLOR" {
		if color == "enabled" {
			_ = os.Setenv("GHORG_COLOR", "enabled")
			return
		}

		if color == "disabled" {
			_ = os.Setenv("GHORG_COLOR", "disabled")
			return
		}

		if viper.GetString(envVar) == "enabled" {
			_ = os.Setenv("GHORG_COLOR", "enabled")
			return
		}
	}

	// When a user does not set value in $HOME/.config/ghorg/conf.yaml set the default values, else set env to what they have added to the file.
	if viper.GetString(envVar) == "" {
		switch envVar {
		case "GHORG_ABSOLUTE_PATH_TO_CLONE_TO":
			_ = os.Setenv(envVar, configs.GetAbsolutePathToCloneTo())
		case "GHORG_IGNORE_PATH":
			_ = os.Setenv(envVar, configs.GhorgIgnoreLocation())
		case "GHORG_ONLY_PATH":
			_ = os.Setenv(envVar, configs.GhorgOnlyLocation())
		case "GHORG_RECLONE_PATH":
			_ = os.Setenv(envVar, configs.GhorgReCloneLocation())
		case "GHORG_CLONE_PROTOCOL":
			_ = os.Setenv(envVar, "https")
		case "GHORG_CLONE_TYPE":
			_ = os.Setenv(envVar, "org")
		case "GHORG_SCM_TYPE":
			_ = os.Setenv(envVar, "github")
		case "GHORG_SKIP_ARCHIVED":
			_ = os.Setenv(envVar, "false")
		case "GHORG_OUTPUT_DIR_ARCHIVED":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INCLUDE_SUBMODULES":
			_ = os.Setenv(envVar, "false")
		case "GHORG_SKIP_FORKS":
			_ = os.Setenv(envVar, "false")
		case "GHORG_CLONE_WIKI":
			_ = os.Setenv(envVar, "false")
		case "GHORG_CLONE_SNIPPETS":
			_ = os.Setenv(envVar, "false")
		case "GHORG_NO_CLEAN":
			_ = os.Setenv(envVar, "false")
		case "GHORG_CRON_TIMER_MINUTES":
			_ = os.Setenv(envVar, "60")
		case "GHORG_RECLONE_SERVER_PORT":
			_ = os.Setenv(envVar, ":8080")
		case "GHORG_FETCH_ALL":
			_ = os.Setenv(envVar, "false")
		case "GHORG_FETCH_GIT_LFS":
			_ = os.Setenv(envVar, "false")
		case "GHORG_FETCH_PRUNE":
			_ = os.Setenv(envVar, "false")
		case "GHORG_PROTECT_LOCAL":
			_ = os.Setenv(envVar, "false")
		case "GHORG_DRY_RUN":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INCLUDE_SCM_DATA":
			_ = os.Setenv(envVar, "false")
		case "GHORG_PRUNE":
			_ = os.Setenv(envVar, "false")
		case "GHORG_PRUNE_NO_CONFIRM":
			_ = os.Setenv(envVar, "false")
		case "GHORG_PRUNE_UNTOUCHED":
			_ = os.Setenv(envVar, "false")
		case "GHORG_PRUNE_UNTOUCHED_NO_CONFIRM":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INSECURE_GITLAB_CLIENT":
			_ = os.Setenv(envVar, "false")
		case "GHORG_GITLAB_INCLUDE_SHARED_PROJECTS":
			_ = os.Setenv(envVar, "true")
		case "GHORG_INSECURE_GITEA_CLIENT":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INSECURE_CODEBERG_CLIENT":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INSECURE_BITBUCKET_CLIENT":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INSECURE_SOURCEHUT_CLIENT":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INSECURE_PHORGE_CLIENT":
			_ = os.Setenv(envVar, "false")
		case "GHORG_INSECURE_AZUREDEVOPS_CLIENT":
			_ = os.Setenv(envVar, "false")
		case "GHORG_GITHUB_USER_OPTION":
			_ = os.Setenv(envVar, "owner")
		case "GHORG_BACKUP":
			_ = os.Setenv(envVar, "false")
		case "GHORG_PRESERVE_SCM_HOSTNAME":
			_ = os.Setenv(envVar, "false")
		case "GHORG_NO_TOKEN":
			_ = os.Setenv(envVar, "false")
		case "GHORG_NO_DIR_SIZE":
			_ = os.Setenv(envVar, "false")
		case "GHORG_RECLONE_ENV_CONFIG_ONLY":
			_ = os.Setenv(envVar, "false")
		case "GHORG_RECLONE_QUIET":
			_ = os.Setenv(envVar, "false")
		case "GHORG_COLOR":
			_ = os.Setenv(envVar, "disabled")
		case "GHORG_PRESERVE_DIRECTORY_STRUCTURE":
			_ = os.Setenv(envVar, "false")
		case "GHORG_CONCURRENCY":
			_ = os.Setenv(envVar, "25")
		case "GHORG_CLONE_DELAY_SECONDS":
			_ = os.Setenv(envVar, "0")
		case "GHORG_RATE_LIMIT_WAIT_SECONDS":
			_ = os.Setenv(envVar, "120")
		case "GHORG_RATE_LIMIT_RETRIES":
			_ = os.Setenv(envVar, "5")
		case "GHORG_QUIET":
			_ = os.Setenv(envVar, "false")
		case "GHORG_STATS_ENABLED":
			_ = os.Setenv(envVar, "false")
		case "GHORG_PPROF":
			_ = os.Setenv(envVar, "false")
		case "GHORG_TRACE":
			_ = os.Setenv(envVar, "false")
		case "GHORG_EXIT_CODE_ON_CLONE_INFOS":
			_ = os.Setenv(envVar, "0")
		case "GHORG_EXIT_CODE_ON_CLONE_ISSUES":
			_ = os.Setenv(envVar, "1")
		case "GHORG_GITHUB_TOKEN_FROM_GITHUB_APP":
			_ = os.Setenv(envVar, "false")
		case "GHORG_GITHUB_USER_GISTS":
			_ = os.Setenv(envVar, "false")
		case "GHORG_SSH_HOSTNAME":
			_ = os.Setenv(envVar, "")
		}
	} else {
		s := viper.GetString(envVar)
		// envs that need a trailing slash
		switch envVar {
		case "GHORG_SCM_BASE_URL":
			_ = os.Setenv(envVar, configs.EnsureTrailingSlashOnURL(s))
		case "GHORG_ABSOLUTE_PATH_TO_CLONE_TO":
			_ = os.Setenv(envVar, configs.EnsureTrailingSlashOnFilePath(s))
		default:
			_ = os.Setenv(envVar, s)
		}
	}

	if os.Getenv("GHORG_DEBUG") != "" {
		fmt.Printf("%s: %s\n", envVar, os.Getenv(envVar))
	}
}

func InitConfig() {
	curDir, _ := os.Getwd()
	localConfig := filepath.Join(curDir, "ghorg.yaml")

	if config != "" {
		viper.SetConfigFile(config)
		_ = os.Setenv("GHORG_CONFIG", config)
	} else if os.Getenv("GHORG_CONFIG") != "" {
		// TODO maybe check if config is valid etc ...
		viper.SetConfigFile(os.Getenv("GHORG_CONFIG"))
	} else if _, err := os.Stat(localConfig); !errors.Is(err, os.ErrNotExist) {
		viper.SetConfigFile(localConfig)
		_ = os.Setenv("GHORG_CONFIG", localConfig)
	} else {
		config = configs.DefaultConfFile()
		viper.SetConfigType("yaml")
		viper.AddConfigPath(configs.GhorgConfDir())
		viper.SetConfigName("conf")
		_ = os.Setenv("GHORG_CONFIG", configs.DefaultConfFile())
	}

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); ok {
			_ = os.Setenv("GHORG_CONFIG", "none")
		} else {
			colorlog.PrintError(fmt.Sprintf("Something unexpected happened reading configuration file: %s, err: %s", os.Getenv("GHORG_CONFIG"), err))
			os.Exit(1)
		}
	}

	if os.Getenv("GHORG_DEBUG") != "" {
		fmt.Println("-------- Setting Default ENV values ---------")
		if os.Getenv("GHORG_CONCURRENCY_DEBUG") == "" {
			fmt.Println("Setting concurrency to 1, this can be overwritten by setting GHORG_CONCURRENCY_DEBUG; however when using concurrency with GHORG_DEBUG, not all debugging output will be printed in serial order.")
			_ = os.Setenv("GHORG_CONCURRENCY", "1")
		}
	}

	getOrSetDefaults("GHORG_ABSOLUTE_PATH_TO_CLONE_TO")
	getOrSetDefaults("GHORG_BRANCH")
	getOrSetDefaults("GHORG_CLONE_PROTOCOL")
	getOrSetDefaults("GHORG_CLONE_TYPE")
	getOrSetDefaults("GHORG_SCM_TYPE")
	getOrSetDefaults("GHORG_PRESERVE_SCM_HOSTNAME")
	getOrSetDefaults("GHORG_SKIP_ARCHIVED")
	getOrSetDefaults("GHORG_OUTPUT_DIR_ARCHIVED")
	getOrSetDefaults("GHORG_SKIP_FORKS")
	getOrSetDefaults("GHORG_NO_CLEAN")
	getOrSetDefaults("GHORG_NO_TOKEN")
	getOrSetDefaults("GHORG_NO_DIR_SIZE")
	getOrSetDefaults("GHORG_FETCH_ALL")
	getOrSetDefaults("GHORG_FETCH_GIT_LFS")
	getOrSetDefaults("GHORG_FETCH_PRUNE")
	getOrSetDefaults("GHORG_PROTECT_LOCAL")
	getOrSetDefaults("GHORG_PRUNE")
	getOrSetDefaults("GHORG_PRUNE_NO_CONFIRM")
	getOrSetDefaults("GHORG_PRUNE_UNTOUCHED")
	getOrSetDefaults("GHORG_PRUNE_UNTOUCHED_NO_CONFIRM")
	getOrSetDefaults("GHORG_DRY_RUN")
	getOrSetDefaults("GHORG_INCLUDE_SCM_DATA")
	getOrSetDefaults("GHORG_GITHUB_USER_OPTION")
	getOrSetDefaults("GHORG_CLONE_WIKI")
	getOrSetDefaults("GHORG_CLONE_SNIPPETS")
	getOrSetDefaults("GHORG_INSECURE_GITLAB_CLIENT")
	getOrSetDefaults("GHORG_INSECURE_GITEA_CLIENT")
	getOrSetDefaults("GHORG_INSECURE_CODEBERG_CLIENT")
	getOrSetDefaults("GHORG_INSECURE_BITBUCKET_CLIENT")
	getOrSetDefaults("GHORG_INSECURE_SOURCEHUT_CLIENT")
	getOrSetDefaults("GHORG_INSECURE_PHORGE_CLIENT")
	getOrSetDefaults("GHORG_INSECURE_AZUREDEVOPS_CLIENT")
	getOrSetDefaults("GHORG_BACKUP")
	getOrSetDefaults("GHORG_RECLONE_ENV_CONFIG_ONLY")
	getOrSetDefaults("GHORG_RECLONE_QUIET")
	getOrSetDefaults("GHORG_CONCURRENCY")
	getOrSetDefaults("GHORG_CLONE_DELAY_SECONDS")
	getOrSetDefaults("GHORG_RATE_LIMIT_WAIT_SECONDS")
	getOrSetDefaults("GHORG_RATE_LIMIT_RETRIES")
	getOrSetDefaults("GHORG_INCLUDE_SUBMODULES")
	getOrSetDefaults("GHORG_EXIT_CODE_ON_CLONE_INFOS")
	getOrSetDefaults("GHORG_EXIT_CODE_ON_CLONE_ISSUES")
	getOrSetDefaults("GHORG_STATS_ENABLED")
	getOrSetDefaults("GHORG_PPROF")
	getOrSetDefaults("GHORG_TRACE")
	getOrSetDefaults("GHORG_CRON_TIMER_MINUTES")
	getOrSetDefaults("GHORG_RECLONE_SERVER_PORT")
	// Optionally set
	getOrSetDefaults("GHORG_TOKEN_CMD")
	getOrSetDefaults("GHORG_TARGET_REPOS_PATH")
	getOrSetDefaults("GHORG_REPO_FILTER_HOOK")
	getOrSetDefaults("GHORG_REPORT_FILE")
	getOrSetDefaults("GHORG_CLONE_DEPTH")
	getOrSetDefaults("GHORG_GITHUB_TOKEN")
	getOrSetDefaults("GHORG_GITHUB_TOKEN_FROM_GITHUB_APP")
	getOrSetDefaults("GHORG_GITHUB_USER_GISTS")
	getOrSetDefaults("GHORG_GITHUB_FILTER_LANGUAGE")
	getOrSetDefaults("GHORG_GITHUB_REPO_LIST_CONCURRENCY")
	getOrSetDefaults("GHORG_COLOR")
	getOrSetDefaults("GHORG_TOPICS")
	getOrSetDefaults("GHORG_GITLAB_TOKEN")
	getOrSetDefaults("GHORG_BITBUCKET_USERNAME")
	getOrSetDefaults("GHORG_BITBUCKET_APP_PASSWORD")
	getOrSetDefaults("GHORG_BITBUCKET_OAUTH_TOKEN")
	getOrSetDefaults("GHORG_BITBUCKET_API_TOKEN")
	getOrSetDefaults("GHORG_BITBUCKET_API_EMAIL")
	getOrSetDefaults("GHORG_SCM_BASE_URL")
	getOrSetDefaults("GHORG_PRESERVE_DIRECTORY_STRUCTURE")
	getOrSetDefaults("GHORG_OUTPUT_DIR")
	getOrSetDefaults("GHORG_MATCH_REGEX")
	getOrSetDefaults("GHORG_EXCLUDE_MATCH_REGEX")
	getOrSetDefaults("GHORG_MATCH_PREFIX")
	getOrSetDefaults("GHORG_EXCLUDE_MATCH_PREFIX")
	getOrSetDefaults("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX")
	getOrSetDefaults("GHORG_GITLAB_GROUP_MATCH_REGEX")
	getOrSetDefaults("GHORG_GITLAB_INCLUDE_SHARED_PROJECTS")
	getOrSetDefaults("GHORG_IGNORE_PATH")
	getOrSetDefaults("GHORG_ONLY_PATH")
	getOrSetDefaults("GHORG_RECLONE_PATH")
	getOrSetDefaults("GHORG_QUIET")
	getOrSetDefaults("GHORG_GIT_FILTER")
	getOrSetDefaults("GHORG_GITEA_TOKEN")
	getOrSetDefaults("GHORG_CODEBERG_TOKEN")
	getOrSetDefaults("GHORG_SOURCEHUT_TOKEN")
	getOrSetDefaults("GHORG_PHORGE_TOKEN")
	getOrSetDefaults("GHORG_AZUREDEVOPS_TOKEN")
	getOrSetDefaults("GHORG_INSECURE_GITEA_CLIENT")
	getOrSetDefaults("GHORG_SSH_HOSTNAME")
	getOrSetDefaults("GHORG_GITHUB_APP_PEM_PATH")
	getOrSetDefaults("GHORG_GITHUB_APP_INSTALLATION_ID")
	getOrSetDefaults("GHORG_GITHUB_APP_ID")

	if os.Getenv("GHORG_DEBUG") != "" {
		viper.Debug()
		fmt.Println("Viper config file used:", viper.ConfigFileUsed())
		fmt.Printf("GHORG_CONFIG SET TO: %s\n", os.Getenv("GHORG_CONFIG"))
	}
}

func init() {
	cobra.OnInitialize(InitConfig)

	rootCmd.PersistentFlags().StringVar(&color, "color", "", "GHORG_COLOR - Enable or disable colorful terminal output: 'enabled' or 'disabled'. Color improves readability of logs. (default: disabled)")
	rootCmd.PersistentFlags().StringVar(&config, "config", "", "GHORG_CONFIG - Path to a custom configuration file. Allows using multiple configs for different SCM providers or organizations")

	viper.SetDefault("config", configs.DefaultConfFile())
	viper.AutomaticEnv()

	_ = viper.BindPFlag("color", rootCmd.PersistentFlags().Lookup("color"))
	_ = viper.BindPFlag("config", rootCmd.PersistentFlags().Lookup("config"))

	cloneCmd.Flags().StringVar(&targetReposPath, "target-repos-path", "", "GHORG_TARGET_REPOS_PATH - Path to a file containing a list of specific repository names to clone (one per line). Useful for cloning a subset of repos from an org/user")
	cloneCmd.Flags().StringVar(&repoFilterHook, "repo-filter-hook", "", "GHORG_REPO_FILTER_HOOK - Path to an executable that receives the repo list as a JSON array on stdin and writes the filtered or modified JSON array to stdout. Runs after all built-in filters. Any custom filtering is possible")
	cloneCmd.Flags().BoolVar(&includeSCMData, "include-scm-data", false, "GHORG_INCLUDE_SCM_DATA - Include the object each SCM provider's API returned for a repo as scm_data in the JSON passed to --repo-filter-hook, so the hook can filter on any field. Not supported on Bitbucket Cloud")
	cloneCmd.Flags().StringVar(&protocol, "protocol", "", "GHORG_CLONE_PROTOCOL - Protocol to use for cloning: 'ssh' or 'https'. SSH requires proper SSH keys configured. (default: https)")
	cloneCmd.Flags().StringVarP(&path, "path", "p", "", "GHORG_ABSOLUTE_PATH_TO_CLONE_TO - Absolute path where all repos will be cloned. Directory will be created if it doesn't exist. Must start with / (default: $HOME/ghorg)")
	cloneCmd.Flags().StringVarP(&branch, "branch", "b", "", "GHORG_BRANCH - Git branch to checkout after cloning each repository. Useful for cloning specific branches across all repos. (default: master)")
	cloneCmd.Flags().StringVarP(&token, "token", "t", "", "GHORG_GITHUB_TOKEN/GHORG_GITLAB_TOKEN/GHORG_GITEA_TOKEN/GHORG_CODEBERG_TOKEN/GHORG_BITBUCKET_APP_PASSWORD/GHORG_BITBUCKET_API_TOKEN/GHORG_BITBUCKET_OAUTH_TOKEN/GHORG_SOURCEHUT_TOKEN/GHORG_PHORGE_TOKEN/GHORG_AZUREDEVOPS_TOKEN - Personal access token or API token for authentication with your SCM provider. Required for private repos")
	cloneCmd.Flags().StringVarP(&bitbucketUsername, "bitbucket-username", "", "", "GHORG_BITBUCKET_USERNAME - Bitbucket only: Username for legacy app password authentication. Required when using app passwords")
	cloneCmd.Flags().StringVarP(&bitbucketAPIEmail, "bitbucket-api-email", "", "", "GHORG_BITBUCKET_API_EMAIL - Bitbucket only: Email address for modern API token authentication. Use this instead of username for API tokens")
	cloneCmd.Flags().StringVarP(&scmType, "scm", "s", "", "GHORG_SCM_TYPE - Source code management platform to clone from: github, gitlab, gitea, codeberg, bitbucket, sourcehut, phorge, or azuredevops (default: github)")
	cloneCmd.Flags().StringVarP(&cloneType, "clone-type", "c", "", "GHORG_CLONE_TYPE - Target type to clone: 'org' for organization/group or 'user' for individual user repositories (default: org)")
	cloneCmd.Flags().BoolVar(&skipArchived, "skip-archived", false, "GHORG_SKIP_ARCHIVED - Skip archived/read-only repositories during cloning. Supported on GitHub, GitLab, and Gitea. Takes precedence over --output-dir-archived")
	cloneCmd.Flags().BoolVar(&outputDirArchived, "output-dir-archived", false, "GHORG_OUTPUT_DIR_ARCHIVED - Clone archived repositories into a _ghorg_archive folder inside the output directory, so they stay out of the repos you use. An existing clone is moved when a repo is archived or unarchived. With --preserve-dir the group's folders are kept inside _ghorg_archive. Ignored when --skip-archived is set. GitHub, GitLab, Gitea, and Codeberg only")
	cloneCmd.Flags().BoolVar(&noClean, "no-clean", false, "GHORG_NO_CLEAN - Only clone new repositories without running 'git clean' on existing ones. Use this to preserve local changes in already-cloned repos")
	cloneCmd.Flags().BoolVar(&prune, "prune", false, "GHORG_PRUNE - Remove local repositories that no longer exist remotely. When used with --skip-archived, also removes archived repos locally. Prompts before deletion unless combined with --prune-no-confirm. With --protect-local, repositories with uncommitted changes, commits not on the remote, or stashes are not removed")
	cloneCmd.Flags().BoolVar(&pruneNoConfirm, "prune-no-confirm", false, "GHORG_PRUNE_NO_CONFIRM - Skip confirmation prompts when pruning repositories. Use with caution as this will delete directories without asking")
	cloneCmd.Flags().BoolVar(&fetchAll, "fetch-all", false, "GHORG_FETCH_ALL - Fetch all remote branches for each repository using 'git fetch --all'. Useful for getting complete branch information")
	cloneCmd.Flags().BoolVar(&fetchGitLfs, "fetch-git-lfs", false, "GHORG_FETCH_GIT_LFS - Fetch git LFS (large file storage) content for each repository using 'git lfs fetch --all'. Useful for backing up repositories that use Git LFS.")
	cloneCmd.Flags().BoolVar(&fetchPrune, "fetch-prune", false, "GHORG_FETCH_PRUNE - Remove stale remote-tracking branches during fetch (adds --prune to git fetch). Only applies when --fetch-all is used. Note: This is different from --prune which removes local clone directories")
	cloneCmd.Flags().BoolVar(&dryRun, "dry-run", false, "GHORG_DRY_RUN - Simulate the clone operation without actually cloning repositories. Shows what would be cloned for testing/verification")
	cloneCmd.Flags().BoolVar(&insecureGitlabClient, "insecure-gitlab-client", false, "GHORG_INSECURE_GITLAB_CLIENT - Skip TLS certificate verification for self-hosted GitLab instances. Use only for internal/trusted instances")
	cloneCmd.Flags().BoolVar(&insecureGiteaClient, "insecure-gitea-client", false, "GHORG_INSECURE_GITEA_CLIENT - Allow connections to Gitea instances using HTTP instead of HTTPS. Required for non-SSL Gitea servers")
	cloneCmd.Flags().BoolVar(&insecureCodebergClient, "insecure-codeberg-client", false, "GHORG_INSECURE_CODEBERG_CLIENT - Allow connections to self-hosted Forgejo instances using HTTP instead of HTTPS when using --scm=codeberg. Required for non-SSL servers")
	cloneCmd.Flags().BoolVar(&insecureBitbucketClient, "insecure-bitbucket-client", false, "GHORG_INSECURE_BITBUCKET_CLIENT - Allow connections to Bitbucket Server instances using HTTP. Required for non-SSL Bitbucket servers")
	cloneCmd.Flags().BoolVar(&insecurePhorgeClient, "insecure-phorge-client", false, "GHORG_INSECURE_PHORGE_CLIENT - Allow connections to Phorge instances using HTTP. Required for non-SSL Phorge servers")
	cloneCmd.Flags().BoolVar(&insecureAzureDevOpsClient, "insecure-azuredevops-client", false, "GHORG_INSECURE_AZUREDEVOPS_CLIENT - Allow connections to an Azure DevOps Server using HTTP. Required for non-SSL servers")
	cloneCmd.Flags().BoolVar(&insecureSourcehutClient, "insecure-sourcehut-client", false, "GHORG_INSECURE_SOURCEHUT_CLIENT - Allow connections to Sourcehut instances using HTTP. Required for non-SSL Sourcehut servers")
	cloneCmd.Flags().BoolVar(&cloneWiki, "clone-wiki", false, "GHORG_CLONE_WIKI - Additionally clone wiki pages associated with each repository if they exist")
	cloneCmd.Flags().BoolVar(&cloneSnippets, "clone-snippets", false, "GHORG_CLONE_SNIPPETS - Additionally clone all code snippets/gists. GitLab only")
	cloneCmd.Flags().BoolVar(&skipForks, "skip-forks", false, "GHORG_SKIP_FORKS - Skip repositories that are forks of other repositories. Supported on GitHub, GitLab, Gitea, and Azure DevOps")
	cloneCmd.Flags().BoolVar(&noToken, "no-token", false, "GHORG_NO_TOKEN - Run without authentication token. Only works if your SCM server allows unauthenticated API access (typically for public repos only)")
	cloneCmd.Flags().BoolVar(&noDirSize, "no-dir-size", false, "GHORG_NO_DIR_SIZE - Skip calculating total directory size at the end of cloning. Improves performance when cloning many/large repositories")
	cloneCmd.Flags().BoolVar(&preserveDir, "preserve-dir", false, "GHORG_PRESERVE_DIRECTORY_STRUCTURE - Preserve GitLab's group/subgroup hierarchy (e.g., company/unit/subunit/app) or Azure DevOps' project/repo layout in local directory structure. GitLab and Azure DevOps only")
	cloneCmd.Flags().BoolVar(&backup, "backup", false, "GHORG_BACKUP - Create bare mirror clones suitable for backups. No working directory, includes all refs. Ignores --branch flag")
	cloneCmd.Flags().BoolVar(&quietMode, "quiet", false, "GHORG_QUIET - Reduce output to only critical messages. Useful for scripting or when you don't want verbose logging")
	cloneCmd.Flags().BoolVar(&includeSubmodules, "include-submodules", false, "GHORG_INCLUDE_SUBMODULES - Initialize and update git submodules for all repositories. Applies to both clone and pull operations")
	cloneCmd.Flags().StringVar(&reportFile, "report-file", "", "GHORG_REPORT_FILE - Path to write a JSON report of the clone to, listing each repo with its path, the action taken, and whether it succeeded, was skipped, or failed. Replaced on every run. Useful for pipelines that need to know which repos failed")
	cloneCmd.Flags().BoolVar(&ghorgStatsEnabled, "stats-enabled", false, "GHORG_STATS_ENABLED - Generate a CSV file (_ghorg_stats.csv) with statistics about each clone (commits, size, etc). Useful for tracking repository metrics over time")
	cloneCmd.Flags().BoolVar(&ghorgPprofEnabled, "pprof", false, "GHORG_PPROF - Enable pprof profiling of the clone. Writes CPU (ghorg-cpu.pprof), heap (ghorg-heap.pprof), goroutine (ghorg-goroutine.pprof), block (ghorg-block.pprof) and mutex (ghorg-mutex.pprof) profiles to the current working directory, analyze with 'go tool pprof'")
	cloneCmd.Flags().BoolVar(&ghorgTraceEnabled, "trace", false, "GHORG_TRACE - Enable runtime execution tracing of the clone. Writes a trace (ghorg-trace.out) to the current working directory, analyze with 'go tool trace'. Trace files can get large on big clones")
	cloneCmd.Flags().BoolVar(&ghorgPreserveScmHostname, "preserve-scm-hostname", false, "GHORG_PRESERVE_SCM_HOSTNAME - Organize clones into subdirectories by SCM hostname (e.g., github.com/kubernetes, gitlab.com/myorg). Useful when cloning from multiple SCM providers")
	cloneCmd.Flags().BoolVar(&ghorgPruneUntouched, "prune-untouched", false, "GHORG_PRUNE_UNTOUCHED - Remove local repositories without uncommitted changes. See sample-conf.yaml for details. Prompts before deletion unless using --prune-untouched-no-confirm")
	cloneCmd.Flags().BoolVar(&ghorgPruneUntouchedNoConfirm, "prune-untouched-no-confirm", false, "GHORG_PRUNE_UNTOUCHED_NO_CONFIRM - Skip confirmation when pruning untouched repositories. Use with caution")
	cloneCmd.Flags().BoolVar(&protectLocal, "protect-local", false, "GHORG_PROTECT_LOCAL - Skip updating repositories with uncommitted changes or unpushed commits. With --prune, also skip removing repositories with uncommitted changes, commits not on the remote, or stashes. Use this to safely re-clone without losing local work")
	cloneCmd.Flags().StringVarP(&baseURL, "base-url", "", "", "GHORG_SCM_BASE_URL - Base URL for self-hosted SCM instances. For GitHub Enterprise use format: https://github.example.com/api/v3. Required for self-hosted GitLab, Gitea, and GitHub")
	cloneCmd.Flags().StringVarP(&concurrency, "concurrency", "", "", "GHORG_CONCURRENCY - Maximum number of concurrent clone operations (goroutines). Higher values speed up cloning but use more resources. (default: 25)")
	cloneCmd.Flags().StringVarP(&cloneDelaySeconds, "clone-delay-seconds", "", "", "GHORG_CLONE_DELAY_SECONDS - Delay in seconds between each clone operation. Useful for rate limiting or reducing server load. Auto-sets concurrency to 1 when > 0 (default: 0)")
	cloneCmd.Flags().StringVarP(&rateLimitWaitSeconds, "rate-limit-wait-seconds", "", "", "GHORG_RATE_LIMIT_WAIT_SECONDS - Seconds to pause all git clones and pulls after a host answers HTTP 429 (rate limited), before retrying (default: 120)")
	cloneCmd.Flags().StringVarP(&rateLimitRetries, "rate-limit-retries", "", "", "GHORG_RATE_LIMIT_RETRIES - Times to retry a clone or pull that a host answered with HTTP 429 (rate limited). 0 turns retrying off (default: 5)")
	cloneCmd.Flags().StringVarP(&cloneDepth, "clone-depth", "", "", "GHORG_CLONE_DEPTH - Create shallow clones with limited history (e.g., --clone-depth=1 for latest commit only). Reduces clone time and disk usage")
	cloneCmd.Flags().StringVarP(&topics, "topics", "", "", "GHORG_TOPICS - Comma-separated list of GitHub/Gitea topics to filter repositories (e.g., --topics=docker,kubernetes). Only clones repos with matching topics")
	cloneCmd.Flags().StringVarP(&outputDir, "output-dir", "", "", "GHORG_OUTPUT_DIR - Custom name for the directory where repositories will be cloned. (default: name of org/user being cloned)")
	cloneCmd.Flags().StringVarP(&matchPrefix, "match-prefix", "", "", "GHORG_MATCH_PREFIX - Only clone repositories with names starting with specified prefix(es). Comma-separated list supported (e.g., --match-prefix=frontend,backend)")
	cloneCmd.Flags().StringVarP(&excludeMatchPrefix, "exclude-match-prefix", "", "", "GHORG_EXCLUDE_MATCH_PREFIX - Exclude repositories with names starting with specified prefix(es). Comma-separated list supported")
	cloneCmd.Flags().StringVarP(&matchRegex, "match-regex", "", "", "GHORG_MATCH_REGEX - Only clone repositories whose names match the provided regular expression (e.g., --match-regex='^app-.*')")
	cloneCmd.Flags().StringVarP(&excludeMatchRegex, "exclude-match-regex", "", "", "GHORG_EXCLUDE_MATCH_REGEX - Exclude repositories whose names match the provided regular expression")
	cloneCmd.Flags().StringVarP(&gitlabGroupExcludeMatchRegex, "gitlab-group-exclude-match-regex", "", "", "GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX - GitLab only: Exclude projects whose full path (group/subgroup/project) matches the regex (e.g., --gitlab-group-exclude-match-regex='^sandbox/')")
	cloneCmd.Flags().StringVarP(&gitlabGroupMatchRegex, "gitlab-group-match-regex", "", "", "GHORG_GITLAB_GROUP_MATCH_REGEX - GitLab only: Only clone projects whose full path (group/subgroup/project) matches the regex (e.g., --gitlab-group-match-regex='^team-a/')")
	cloneCmd.Flags().BoolVar(&gitlabIncludeSharedProjects, "gitlab-include-shared-projects", true, "GHORG_GITLAB_INCLUDE_SHARED_PROJECTS - GitLab only: Include projects shared with the group, not just those owned by it. Set to false to skip shared projects (default: true)")
	cloneCmd.Flags().StringVarP(&ghorgIgnorePath, "ghorgignore-path", "", "", "GHORG_IGNORE_PATH - Custom path to ghorgignore file (similar to .gitignore but for repos). Default: $HOME/.config/ghorg/ghorgignore")
	cloneCmd.Flags().StringVarP(&ghorgOnlyPath, "ghorgonly-path", "", "", "GHORG_ONLY_PATH - Custom path to ghorgonly file (whitelist of repos to clone). Default: $HOME/.config/ghorg/ghorgonly")
	cloneCmd.Flags().StringVarP(&exitCodeOnCloneInfos, "exit-code-on-clone-infos", "", "", "GHORG_EXIT_CODE_ON_CLONE_INFOS - Exit code when informational messages occur during cloning (non-critical issues). Useful for CI/CD pipelines (default: 0)")
	cloneCmd.Flags().StringVarP(&exitCodeOnCloneIssues, "exit-code-on-clone-issues", "", "", "GHORG_EXIT_CODE_ON_CLONE_ISSUES - Exit code when issues/errors occur during cloning. Useful for CI/CD failure detection (default: 1)")
	cloneCmd.Flags().StringVarP(&gitFilter, "git-filter", "", "", "GHORG_GIT_FILTER - Arguments to pass to git's --filter flag. Use --git-filter=blob:none to exclude binary objects and reduce clone size. Requires git 2.19+")
	cloneCmd.Flags().BoolVarP(&githubTokenFromGithubApp, "github-token-from-github-app", "", false, "GHORG_GITHUB_TOKEN_FROM_GITHUB_APP - GitHub only: Treat the provided token as a GitHub App token (when obtained outside ghorg). Use with pre-generated app tokens")
	cloneCmd.Flags().BoolVarP(&githubUserGists, "github-user-gists", "", false, "GHORG_GITHUB_USER_GISTS - GitHub only: Clone all of a user's gists into clone-dir/ghorg-gists. Requires --clone-type=user and --scm=github")
	cloneCmd.Flags().StringVarP(&githubAppPemPath, "github-app-pem-path", "", "", "GHORG_GITHUB_APP_PEM_PATH - GitHub only: Path to GitHub App private key (.pem file) for app-based authentication. Requires --github-app-id and --github-app-installation-id")
	cloneCmd.Flags().StringVarP(&githubAppInstallationID, "github-app-installation-id", "", "", "GHORG_GITHUB_APP_INSTALLATION_ID - GitHub only: Installation ID for GitHub App authentication. Find in org settings URL")
	cloneCmd.Flags().StringVarP(&githubFilterLanguage, "github-filter-language", "", "", "GHORG_GITHUB_FILTER_LANGUAGE - GitHub only: Filter repositories by programming language. Comma-separated values (e.g., --github-filter-language=go,python)")
	cloneCmd.Flags().StringVarP(&githubRepoListConcurrency, "github-repo-list-concurrency", "", "", "GHORG_GITHUB_REPO_LIST_CONCURRENCY - GitHub only: Max concurrent REST requests when listing org/user repos (API pagination). If unset, all pages are fetched in parallel (fastest; may hit GitHub secondary rate limits on huge orgs). Set to a lower number (e.g. 8 or 1) to throttle listing. Separate from GHORG_CONCURRENCY (git clones only).")
	cloneCmd.Flags().StringVarP(&githubUserOption, "github-user-option", "", "", "GHORG_GITHUB_USER_OPTION - GitHub only: When using --clone-type=user, specify which repos to include: 'all', 'owner' (created by user), 'member' (contributed to), or 'stars' (repositories the user has starred). (default: owner)")
	cloneCmd.Flags().StringVarP(&githubAppID, "github-app-id", "", "", "GHORG_GITHUB_APP_ID - GitHub only: GitHub App ID for app-based authentication. Required with --github-app-pem-path")
	cloneCmd.Flags().StringVar(&sshHostname, "ssh-hostname", "", "GHORG_SSH_HOSTNAME - Custom hostname to use in SSH clone URLs. Useful for SSH aliases in ~/.ssh/config (e.g., --ssh-hostname=my-github-alias creates git@my-github-alias:org/repo.git URLs)")

	reCloneCmd.Flags().StringVarP(&ghorgReClonePath, "reclone-path", "", "", "GHORG_RECLONE_PATH - If you want to set a path other than $HOME/.config/ghorg/reclone.yaml for your reclone configuration")
	reCloneCmd.Flags().StringVar(&sshHostname, "ssh-hostname", "", "GHORG_SSH_HOSTNAME - Custom hostname to use in SSH clone URLs. Useful for SSH aliases in ~/.ssh/config (e.g., --ssh-hostname=my-github-alias creates git@my-github-alias:org/repo.git URLs)")
	reCloneCmd.Flags().BoolVar(&ghorgReCloneQuiet, "quiet", false, "GHORG_RECLONE_QUIET - Quiet logging output")
	reCloneCmd.Flags().BoolVar(&ghorgReCloneList, "list", false, "Prints reclone commands and optional descriptions to stdout then will exit 0. Masks -t/--token values unless the flag itself is quoted, and is only available as a commandline argument")
	reCloneCmd.Flags().BoolVar(&ghorgReCloneEnvConfigOnly, "env-config-only", false, "GHORG_RECLONE_ENV_CONFIG_ONLY - Only use environment variables to set the configuration for all reclones.")

	lsCmd.Flags().BoolP("long", "l", false, "Display detailed information about each clone directory, including size and number of repositories. Note: This may take longer depending on the number and size of the cloned organizations.")
	lsCmd.Flags().BoolP("total", "t", false, "Display total amounts of all repos cloned. Note: This may take longer depending on the number and size of the cloned organizations.")
	pullCmd.Flags().Bool("reset-hard", false, "Destructive. Discard local changes, delete untracked files, and reset each repo to origin's default branch. Flag only, it cannot be set in conf.yaml")
	pullCmd.Flags().String("concurrency", "", "GHORG_CONCURRENCY - Maximum number of repos to update at once. (default: 25)")
	pullCmd.Flags().BoolP("verbose", "v", false, "Show the untracked files and the first 100 lines of git diff HEAD for each repo skipped for local changes. Flag only, it cannot be set in conf.yaml")

	recloneCronCmd.Flags().StringVarP(&cronTimerMinutes, "minutes", "m", "", "GHORG_CRON_TIMER_MINUTES - Number of minutes to run the reclone command on a cron")

	recloneServerCmd.Flags().StringVarP(&recloneServerPort, "port", "p", "", "GHORG_RECLONE_SERVER_PORT - Specifiy the port the reclone server will run on.")

	rootCmd.AddCommand(lsCmd, versionCmd, cloneCmd, reCloneCmd, examplesCmd, recloneServerCmd, recloneCronCmd, pullCmd)
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
