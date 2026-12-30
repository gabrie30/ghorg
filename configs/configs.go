// Package configs sets up the environment. First it sets a number of default envs, then looks in the $HOME/.config/ghorg/conf.yaml to overwrite the defaults. These values will be superseded by any command line flags used
package configs

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"

	"github.com/gabrie30/ghorg/colorlog"
	"github.com/gabrie30/ghorg/scm"
	"github.com/gabrie30/ghorg/utils"

	"github.com/mitchellh/go-homedir"
	"github.com/spf13/viper"
)

var (
	// ErrNoGitHubToken error message when token is not found
	ErrNoGitHubToken = errors.New("could not find a valid github token. GHORG_GITHUB_TOKEN or (--token, -t) flag must be set. Create a personal access token, then set it in your $HOME/.config/ghorg/conf.yaml or use the (--token, -t) flag, see 'GitHub Setup' in README.md")

	// ErrNoGitLabToken error message when token is not found
	ErrNoGitLabToken = errors.New("could not find a valid gitlab token. GHORG_GITLAB_TOKEN or (--token, -t) flag must be set. Create a token from gitlab then set it in your $HOME/.config/ghorg/conf.yaml or use the (--token, -t) flag, see 'GitLab Setup' in README.md")

	// ErrNoGiteaToken error message when token is not found
	ErrNoGiteaToken = errors.New("could not find a valid gitea token. GHORG_GITEA_TOKEN or (--token, -t) flag must be set. Create a token from gitea then set it in your $HOME/.config/ghorg/conf.yaml or use the (--token, -t) flag, see 'Gitea Setup' in README.md")

	// ErrNoPhorgeToken error message when token is not found
	ErrNoPhorgeToken = errors.New("could not find a valid phorge token. GHORG_PHORGE_TOKEN or (--token, -t) flag must be set. Create a Conduit API token in your phorge settings then set it in your $HOME/.config/ghorg/conf.yaml or use the (--token, -t) flag, see 'Phorge Setup' in README.md")

	// ErrNoAzureDevOpsToken error message when token is not found
	ErrNoAzureDevOpsToken = errors.New("could not find a valid azure devops token. GHORG_AZUREDEVOPS_TOKEN or (--token, -t) flag must be set. Create a personal access token with Code (Read) then set it in your $HOME/.config/ghorg/conf.yaml or use the (--token, -t) flag, see 'Azure DevOps Setup' in README.md")

	// ErrNoSourcehutToken error message when token is not found
	ErrNoSourcehutToken = errors.New("could not find a valid sourcehut token. GHORG_SOURCEHUT_TOKEN or (--token, -t) flag must be set. Create a token from sourcehut then set it in your $HOME/.config/ghorg/conf.yaml or use the (--token, -t) flag, see 'Sourcehut Setup' in README.md")

	// ErrNoCodebergToken error message when token is not found
	ErrNoCodebergToken = errors.New("could not find a valid codeberg token. GHORG_CODEBERG_TOKEN or (--token, -t) flag must be set. Create a token from codeberg then set it in your $HOME/.config/ghorg/conf.yaml or use the (--token, -t) flag, see 'Codeberg Setup' in README.md")

	// ErrNoBitbucketUsername error message when no username found
	ErrNoBitbucketUsername = errors.New("could not find bitbucket username. GHORG_BITBUCKET_USERNAME or (--bitbucket-username) must be set to clone repos from bitbucket, see 'BitBucket Setup' in README.md")

	// ErrNoBitbucketAppPassword error message when no app password found
	ErrNoBitbucketAppPassword = errors.New("could not find a valid bitbucket app password. GHORG_BITBUCKET_APP_PASSWORD or (--token, -t) must be set to clone repos from bitbucket, see 'BitBucket Setup' in README.md")

	// ErrNoBitbucketAPIToken error message when no API token found
	ErrNoBitbucketAPIToken = errors.New("could not find a valid bitbucket API token. GHORG_BITBUCKET_API_TOKEN or (--token, -t) must be set to clone repos from bitbucket, see 'BitBucket Setup' in README.md")

	// ErrNoBitbucketAPIEmail error message when no email found for API token auth
	ErrNoBitbucketAPIEmail = errors.New("when using GHORG_BITBUCKET_API_TOKEN, you must also set GHORG_BITBUCKET_API_EMAIL or GHORG_BITBUCKET_USERNAME (your Atlassian account email), see 'BitBucket Setup' in README.md")

	// ErrIncorrectScmType indicates an unsupported scm type being used
	ErrIncorrectScmType = errors.New("GHORG_SCM_TYPE or --scm must be one of " + strings.Join(scm.SupportedClients(), ", "))

	// ErrIncorrectCloneType indicates an unsupported clone type being used
	ErrIncorrectCloneType = errors.New("GHORG_CLONE_TYPE or --clone-type must be one of org or user")

	// ErrIncorrectProtocolType indicates an unsupported protocol type being used
	ErrIncorrectProtocolType = errors.New("GHORG_CLONE_PROTOCOL or --protocol must be one of https or ssh")

	// ErrIncorrectGithubUserOptionValue indicates an incorrectly set GHORG_GITHUB_USER_OPTION value
	ErrIncorrectGithubUserOptionValue = errors.New("GHORG_GITHUB_USER_OPTION or --github-user-option must be one of 'owner', 'member', 'all', or 'stars' and is only available to be used when GHORG_CLONE_TYPE: user or --clone-type=user is set")

	// ErrIncorrectRateLimitWaitSeconds indicates GHORG_RATE_LIMIT_WAIT_SECONDS is not a whole number of seconds
	ErrIncorrectRateLimitWaitSeconds = errors.New("GHORG_RATE_LIMIT_WAIT_SECONDS or --rate-limit-wait-seconds must be a whole number of seconds, 0 or more")

	// ErrIncorrectRateLimitRetries indicates GHORG_RATE_LIMIT_RETRIES is not a whole number
	ErrIncorrectRateLimitRetries = errors.New("GHORG_RATE_LIMIT_RETRIES or --rate-limit-retries must be a whole number, 0 or more")
)

// Load triggers the configs to load first, not sure if this is actually needed
func Load() {}

// GetRequiredString verifies env is set
func GetRequiredString(key string) string {
	value := viper.GetString(key)

	if isZero(value) {
		log.Fatalf("Fatal: '%s' ENV VAR is required", key)
	}

	return value
}

func isZero(value any) bool {
	return value == reflect.Zero(reflect.TypeOf(value)).Interface()
}

// EnsureTrailingSlashOnURL takes a url and ensures a single / is appened
func EnsureTrailingSlashOnURL(s string) string {
	trailing := "/"

	if !strings.HasSuffix(s, trailing) {
		s = s + trailing
	}

	return s
}

func GetAbsolutePathToCloneTo() string {
	path := HomeDir()
	path = filepath.Join(path, "ghorg")
	return EnsureTrailingSlashOnFilePath(path)
}

// EnsureTrailingSlashOnFilePath takes a filepath and ensures a single / is appened
func EnsureTrailingSlashOnFilePath(s string) string {
	trailing := string(os.PathSeparator)

	if !strings.HasSuffix(s, trailing) {
		s = s + trailing
	}

	return s
}

// GhorgIgnoreLocation returns the path of users ghorgignore
func GhorgIgnoreLocation() string {
	ignoreLocation := os.Getenv("GHORG_IGNORE_PATH")
	if ignoreLocation != "" {
		return ignoreLocation
	}

	return filepath.Join(GhorgConfDir(), "ghorgignore")
}

// GhorgOnlyLocation returns the path of users ghorgonly
func GhorgOnlyLocation() string {
	onlyLocation := os.Getenv("GHORG_ONLY_PATH")
	if onlyLocation != "" {
		return onlyLocation
	}

	return filepath.Join(GhorgConfDir(), "ghorgonly")
}

// GhorgReCloneLocation returns the path of users ghorgignore
func GhorgReCloneLocation() string {
	recloneConfLocation := os.Getenv("GHORG_RECLONE_PATH")
	if recloneConfLocation != "" {
		return recloneConfLocation
	}

	return filepath.Join(GhorgConfDir(), "reclone.yaml")
}

// GhorgIgnoreDetected returns true if a ghorgignore file exists.
func GhorgIgnoreDetected() bool {
	_, err := os.Stat(GhorgIgnoreLocation())
	return !os.IsNotExist(err)
}

// GhorgOnlyDetected returns true if a ghorgonly file exists.
func GhorgOnlyDetected() bool {
	_, err := os.Stat(GhorgOnlyLocation())
	return !os.IsNotExist(err)
}

// GhorgReCloneDetected returns true if a reclone.yaml file exists.
func GhorgReCloneDetected() bool {
	_, err := os.Stat(GhorgReCloneLocation())
	return !os.IsNotExist(err)
}

// GhorgConfDir returns the ghorg directory path
func GhorgConfDir() string {
	if XConfigHomeSet() {
		xdg := os.Getenv("XDG_CONFIG_HOME")
		return filepath.Join(xdg, "ghorg")
	}

	return filepath.Join(HomeDir(), ".config", "ghorg")
}

// XConfigHomeSet checks for XDG_CONFIG_HOME env set
func XConfigHomeSet() bool {
	return os.Getenv("XDG_CONFIG_HOME") != ""
}

func DefaultConfFile() string {
	return filepath.Join(GhorgConfDir(), "conf.yaml")
}

// HomeDir finds the users home directory
func HomeDir() string {
	home, err := homedir.Dir()
	if err != nil {
		log.Fatal("Error trying to find users home directory")
	}

	return home
}

func GhorgQuiet() bool {
	return os.Getenv("GHORG_QUIET") != ""
}

func IsFilePath(path string) bool {
	pathValue, err := homedir.Expand(path)
	if err != nil {
		log.Fatal("Error while expanding tilde to user home directory")
	}
	info, err := os.Stat(pathValue)
	if err != nil {
		return false
	}
	// Check if it's a regular file (not a directory or a symbolic link)
	if !info.IsDir() && (info.Mode()&os.ModeType == 0) {
		return true
	}
	return false
}

func GetTokenFromFile(path string) string {
	expandedPath, _ := homedir.Expand(path)
	fileContents, err := os.ReadFile(expandedPath)
	if err != nil {
		log.Fatal("Error while reading file")
	}

	// Convert to string and remove all whitespace and control characters
	token := string(fileContents)

	// Remove BOM if present
	if len(token) >= 3 && token[:3] == "\xef\xbb\xbf" {
		token = token[3:]
	}

	// Remove all whitespace and control characters, keeping only printable characters
	var cleaned strings.Builder
	for _, r := range token {
		// Keep only printable ASCII characters (32-126) and exclude space (32)
		// This ensures the token contains only valid characters for HTTP headers
		if r > 32 && r <= 126 {
			cleaned.WriteRune(r)
		}
	}

	return cleaned.String()
}

// runTokenCmd executes GHORG_TOKEN_CMD, if set, and assigns its stdout to the
// token env var for the active scm. This lets users source tokens from an
// external secrets manager (e.g. mise, pass, a keyring CLI) instead of storing
// them in cleartext in conf.yaml. An explicitly set token always takes
// precedence, so the command is only run when no token is already present.
func runTokenCmd() {
	command := os.Getenv("GHORG_TOKEN_CMD")
	if command == "" {
		return
	}

	scmType := os.Getenv("GHORG_SCM_TYPE")

	// Skip running the command when a token is already set for the active scm.
	switch scmType {
	case "github":
		if !isZero(os.Getenv("GHORG_GITHUB_TOKEN")) {
			return
		}
	case "gitlab":
		if !isZero(os.Getenv("GHORG_GITLAB_TOKEN")) {
			return
		}
	case "gitea":
		if !isZero(os.Getenv("GHORG_GITEA_TOKEN")) {
			return
		}
	case "codeberg":
		if !isZero(os.Getenv("GHORG_CODEBERG_TOKEN")) {
			return
		}
	case "sourcehut":
		if !isZero(os.Getenv("GHORG_SOURCEHUT_TOKEN")) {
			return
		}
	case "phorge":
		if !isZero(os.Getenv("GHORG_PHORGE_TOKEN")) {
			return
		}
	case "azuredevops":
		if !isZero(os.Getenv("GHORG_AZUREDEVOPS_TOKEN")) {
			return
		}
	case "bitbucket":
		if !isZero(os.Getenv("GHORG_BITBUCKET_APP_PASSWORD")) || !isZero(os.Getenv("GHORG_BITBUCKET_OAUTH_TOKEN")) || !isZero(os.Getenv("GHORG_BITBUCKET_API_TOKEN")) {
			return
		}
	default:
		return
	}

	var out []byte
	var err error
	if runtime.GOOS == "windows" {
		out, err = exec.Command("cmd", "/C", command).Output()
	} else {
		out, err = exec.Command("sh", "-c", command).Output()
	}
	if err != nil {
		log.Fatalf("Error running GHORG_TOKEN_CMD (%q): %v", command, err)
	}

	token := strings.TrimSpace(string(out))
	if token == "" {
		log.Fatalf("GHORG_TOKEN_CMD (%q) produced no output", command)
	}

	switch scmType {
	case "github":
		_ = os.Setenv("GHORG_GITHUB_TOKEN", token)
	case "gitlab":
		_ = os.Setenv("GHORG_GITLAB_TOKEN", token)
	case "gitea":
		_ = os.Setenv("GHORG_GITEA_TOKEN", token)
	case "codeberg":
		_ = os.Setenv("GHORG_CODEBERG_TOKEN", token)
	case "sourcehut":
		_ = os.Setenv("GHORG_SOURCEHUT_TOKEN", token)
	case "phorge":
		_ = os.Setenv("GHORG_PHORGE_TOKEN", token)
	case "azuredevops":
		_ = os.Setenv("GHORG_AZUREDEVOPS_TOKEN", token)
	case "bitbucket":
		// Mirror the keychain fallback's credential selection: app password when
		// a username is set, API token when an API email is set, else oauth.
		if !isZero(os.Getenv("GHORG_BITBUCKET_USERNAME")) {
			_ = os.Setenv("GHORG_BITBUCKET_APP_PASSWORD", token)
		} else if !isZero(os.Getenv("GHORG_BITBUCKET_API_EMAIL")) {
			_ = os.Setenv("GHORG_BITBUCKET_API_TOKEN", token)
		} else {
			_ = os.Setenv("GHORG_BITBUCKET_OAUTH_TOKEN", token)
		}
	}
}

// GetOrSetToken will set token based on scm
func GetOrSetToken() {
	runTokenCmd()
	switch os.Getenv("GHORG_SCM_TYPE") {
	case "github":
		getOrSetGitHubToken()
	case "gitlab":
		getOrSetGitLabToken()
	case "bitbucket":
		getOrSetBitBucketToken()
	case "gitea":
		getOrSetGiteaToken()
	case "codeberg":
		getOrSetCodebergToken()
	case "sourcehut":
		getOrSetSourcehutToken()
	case "phorge":
		getOrSetPhorgeToken()
	case "azuredevops":
		getOrSetAzureDevOpsToken()
	}
}

func getOrSetGitHubToken() {
	var token = os.Getenv("GHORG_GITHUB_TOKEN")
	if IsFilePath(token) {
		_ = os.Setenv("GHORG_GITHUB_TOKEN", GetTokenFromFile(token))
	}

	if isZero(token) {
		if runtime.GOOS == "windows" {
			return
		}
		cmd := `security find-internet-password -s github.com | grep "acct" | awk -F\" '{ print $4 }'`
		out, _ := exec.Command("bash", "-c", cmd).Output()

		token = strings.TrimSuffix(string(out), "\n")

		_ = os.Setenv("GHORG_GITHUB_TOKEN", token)
	}
}

func getOrSetGitLabToken() {
	token := os.Getenv("GHORG_GITLAB_TOKEN")

	if IsFilePath(token) {
		_ = os.Setenv("GHORG_GITLAB_TOKEN", GetTokenFromFile(token))
	}

	if isZero(token) {
		if runtime.GOOS == "windows" {
			return
		}
		cmd := `security find-internet-password -s gitlab.com | grep "acct" | awk -F\" '{ print $4 }'`
		out, _ := exec.Command("bash", "-c", cmd).Output()

		token = strings.TrimSuffix(string(out), "\n")

		_ = os.Setenv("GHORG_GITLAB_TOKEN", token)
	}
}

func getOrSetBitBucketToken() {
	// Check if API token is set from file path
	apiToken := os.Getenv("GHORG_BITBUCKET_API_TOKEN")
	if apiToken != "" && IsFilePath(apiToken) {
		_ = os.Setenv("GHORG_BITBUCKET_API_TOKEN", GetTokenFromFile(apiToken))
	}

	// Check if app password is set from file path
	appPassword := os.Getenv("GHORG_BITBUCKET_APP_PASSWORD")
	if appPassword != "" && IsFilePath(appPassword) {
		_ = os.Setenv("GHORG_BITBUCKET_APP_PASSWORD", GetTokenFromFile(appPassword))
	}

	// Check if OAuth token is set from file path
	oauthToken := os.Getenv("GHORG_BITBUCKET_OAUTH_TOKEN")
	if oauthToken != "" && IsFilePath(oauthToken) {
		_ = os.Setenv("GHORG_BITBUCKET_OAUTH_TOKEN", GetTokenFromFile(oauthToken))
	}

	var token string
	if isZero(os.Getenv("GHORG_BITBUCKET_APP_PASSWORD")) && isZero(os.Getenv("GHORG_BITBUCKET_OAUTH_TOKEN")) && isZero(os.Getenv("GHORG_BITBUCKET_API_TOKEN")) {
		if runtime.GOOS == "windows" {
			return
		}
		cmd := `security find-internet-password -s bitbucket.com | grep "acct" | awk -F\" '{ print $4 }'`
		out, _ := exec.Command("bash", "-c", cmd).Output()

		token = strings.TrimSuffix(string(out), "\n")

		if !isZero(os.Getenv("GHORG_BITBUCKET_USERNAME")) {
			_ = os.Setenv("GHORG_BITBUCKET_APP_PASSWORD", token)
		} else if !isZero(os.Getenv("GHORG_BITBUCKET_API_EMAIL")) {
			// If API email is set, assume API token auth
			_ = os.Setenv("GHORG_BITBUCKET_API_TOKEN", token)
		} else {
			_ = os.Setenv("GHORG_BITBUCKET_OAUTH_TOKEN", token)
		}
	}
}

func getOrSetGiteaToken() {
	token := os.Getenv("GHORG_GITEA_TOKEN")

	if IsFilePath(token) {
		_ = os.Setenv("GHORG_GITEA_TOKEN", GetTokenFromFile(token))
	}

	if isZero(token) {
		if runtime.GOOS == "windows" {
			return
		}
		_ = os.Setenv("GHORG_GITEA_TOKEN", token)
	}
}

func getOrSetCodebergToken() {
	token := os.Getenv("GHORG_CODEBERG_TOKEN")

	if IsFilePath(token) {
		_ = os.Setenv("GHORG_CODEBERG_TOKEN", GetTokenFromFile(token))
	}

	if isZero(token) {
		if runtime.GOOS == "windows" {
			return
		}
		_ = os.Setenv("GHORG_CODEBERG_TOKEN", token)
	}
}

func getOrSetSourcehutToken() {
	token := os.Getenv("GHORG_SOURCEHUT_TOKEN")

	if IsFilePath(token) {
		_ = os.Setenv("GHORG_SOURCEHUT_TOKEN", GetTokenFromFile(token))
	}

	if isZero(token) {
		if runtime.GOOS == "windows" {
			return
		}
		_ = os.Setenv("GHORG_SOURCEHUT_TOKEN", token)
	}
}

func getOrSetPhorgeToken() {
	token := os.Getenv("GHORG_PHORGE_TOKEN")

	if IsFilePath(token) {
		_ = os.Setenv("GHORG_PHORGE_TOKEN", GetTokenFromFile(token))
	}
}

func getOrSetAzureDevOpsToken() {
	token := os.Getenv("GHORG_AZUREDEVOPS_TOKEN")

	if IsFilePath(token) {
		_ = os.Setenv("GHORG_AZUREDEVOPS_TOKEN", GetTokenFromFile(token))
	}
}

// VerifyTokenSet checks to make sure env is set for the correct scm provider
func VerifyTokenSet() error {

	if os.Getenv("GHORG_NO_TOKEN") == "true" {
		return nil
	}

	scmProvider := os.Getenv("GHORG_SCM_TYPE")

	if scmProvider == "github" && os.Getenv("GHORG_GITHUB_TOKEN") == "" {
		if os.Getenv("GHORG_GITHUB_APP_PEM_PATH") != "" {
			return nil
		}
		return ErrNoGitHubToken
	}

	if scmProvider == "gitlab" && os.Getenv("GHORG_GITLAB_TOKEN") == "" {
		return ErrNoGitLabToken
	}

	if scmProvider == "gitea" && os.Getenv("GHORG_GITEA_TOKEN") == "" {
		return ErrNoGiteaToken
	}

	if scmProvider == "codeberg" && os.Getenv("GHORG_CODEBERG_TOKEN") == "" {
		return ErrNoCodebergToken
	}

	if scmProvider == "sourcehut" && os.Getenv("GHORG_SOURCEHUT_TOKEN") == "" {
		return ErrNoSourcehutToken
	}

	if scmProvider == "phorge" && os.Getenv("GHORG_PHORGE_TOKEN") == "" {
		return ErrNoPhorgeToken
	}

	if scmProvider == "azuredevops" && os.Getenv("GHORG_AZUREDEVOPS_TOKEN") == "" {
		return ErrNoAzureDevOpsToken
	}

	if scmProvider == "bitbucket" {
		// Check for OAuth token first (takes precedence)
		if os.Getenv("GHORG_BITBUCKET_OAUTH_TOKEN") != "" {
			return nil
		}

		// Check for new API token authentication
		if os.Getenv("GHORG_BITBUCKET_API_TOKEN") != "" {
			// API token requires either API email or username for API calls
			if os.Getenv("GHORG_BITBUCKET_API_EMAIL") == "" && os.Getenv("GHORG_BITBUCKET_USERNAME") == "" {
				return ErrNoBitbucketAPIEmail
			}
			return nil
		}

		// Fall back to legacy App Password authentication
		if os.Getenv("GHORG_BITBUCKET_USERNAME") == "" {
			return ErrNoBitbucketUsername
		}

		if os.Getenv("GHORG_BITBUCKET_APP_PASSWORD") == "" {
			return ErrNoBitbucketAppPassword
		}
	}

	return nil
}

func GetCloudScmTypeHostnames() string {
	switch os.Getenv("GHORG_SCM_TYPE") {
	case "github":
		return "github.com"
	case "gitlab":
		return "gitlab.com"
	case "gitea":
		return "gitea.com"
	case "codeberg":
		return "codeberg.org"
	case "bitbucket":
		return "bitbucket.com"
	case "sourcehut":
		return "git.sr.ht"
	case "phorge":
		// Phorge has no hosted cloud offering, so there is no hostname to fall back to
		colorlog.PrintErrorAndExit("GHORG_SCM_BASE_URL or the (--base-url) flag must be set when GHORG_SCM_TYPE is phorge")
		return ""
	case "azuredevops":
		return "dev.azure.com"
	default:
		colorlog.PrintErrorAndExit("Unsupported GHORG_SCM_TYPE")
		return ""
	}
}

// VerifyConfigsSetCorrectly makes sure flags are set to appropriate values
func VerifyConfigsSetCorrectly() error {
	scmType := os.Getenv("GHORG_SCM_TYPE")
	cloneType := os.Getenv("GHORG_CLONE_TYPE")
	protocol := os.Getenv("GHORG_CLONE_PROTOCOL")
	githubUserOption := os.Getenv("GHORG_GITHUB_USER_OPTION")

	if !utils.IsStringInSlice(scmType, scm.SupportedClients()) {
		return ErrIncorrectScmType
	}

	if cloneType != "user" && cloneType != "org" {
		return ErrIncorrectCloneType
	}

	if scmType == "github" && cloneType == "user" {
		if githubUserOption != "owner" && githubUserOption != "all" && githubUserOption != "member" && githubUserOption != "stars" {
			return ErrIncorrectGithubUserOptionValue
		}
	}

	if protocol != "ssh" && protocol != "https" {
		return ErrIncorrectProtocolType
	}

	if !isEmptyOrNonNegativeInt(os.Getenv("GHORG_RATE_LIMIT_WAIT_SECONDS")) {
		return ErrIncorrectRateLimitWaitSeconds
	}

	if !isEmptyOrNonNegativeInt(os.Getenv("GHORG_RATE_LIMIT_RETRIES")) {
		return ErrIncorrectRateLimitRetries
	}

	return nil
}

// isEmptyOrNonNegativeInt reports whether value is empty, so the default applies, or a whole number 0 or more.
func isEmptyOrNonNegativeInt(value string) bool {
	if value == "" {
		return true
	}
	n, err := strconv.Atoi(value)
	return err == nil && n >= 0
}
