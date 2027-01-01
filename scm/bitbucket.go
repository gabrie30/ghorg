package scm

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/gabrie30/ghorg/colorlog"
	"github.com/ktrysmt/go-bitbucket"
)

// compile-time assertion that Bitbucket implements the Client interface
var _ Client = Bitbucket{}

func init() {
	registerClient(Bitbucket{})
}

type Bitbucket struct {
	// extend the bitbucket client
	*bitbucket.Client
	// Fields for Bitbucket Server support
	isServer   bool
	serverURL  string
	httpClient *http.Client
	username   string
	password   string
	// oauthToken is a Bearer token (e.g. a Bitbucket Server personal access token). Takes precedence over username/password.
	oauthToken string
	// Fields for Bitbucket Cloud API Token support
	// When using API tokens, git operations use x-bitbucket-api-token-auth as the username
	useAPIToken bool
	apiToken    string
}

func (Bitbucket) GetType() string {
	return "bitbucket"
}

// GetOrgRepos gets org repos
func (c Bitbucket) GetOrgRepos(targetOrg string) ([]Repo, error) {
	spinningSpinner.Start()
	defer spinningSpinner.Stop()

	if c.isServer {
		return c.getServerProjectRepos(targetOrg)
	}

	// Use Cloud API (existing logic)
	resp, err := c.Repositories.ListForAccount(&bitbucket.RepositoriesOptions{Owner: targetOrg})
	if err != nil {
		return []Repo{}, err
	}

	return c.filter(resp.Items)
}

// GetUserRepos gets user repos from bitbucket
func (c Bitbucket) GetUserRepos(targetUser string) ([]Repo, error) {
	if c.isServer {
		return c.getServerUserRepos(targetUser)
	}

	// Use Cloud API (existing logic)
	resp, err := c.Repositories.ListForAccount(&bitbucket.RepositoriesOptions{Owner: targetUser})
	if err != nil {
		return []Repo{}, err
	}

	return c.filter(resp.Items)
}

// NewClient create new bitbucket scm client
func (Bitbucket) NewClient() (Client, error) {
	user := os.Getenv("GHORG_BITBUCKET_USERNAME")
	password := os.Getenv("GHORG_BITBUCKET_APP_PASSWORD")
	oAuth := os.Getenv("GHORG_BITBUCKET_OAUTH_TOKEN")
	apiToken := os.Getenv("GHORG_BITBUCKET_API_TOKEN")
	apiEmail := os.Getenv("GHORG_BITBUCKET_API_EMAIL")
	baseURL := os.Getenv("GHORG_SCM_BASE_URL")

	// Check if this is a Bitbucket Server instance
	isServer := baseURL != ""

	if isServer {
		// For Bitbucket Server, create a custom client
		httpClient := &http.Client{}

		// Handle insecure connections
		if strings.HasPrefix(baseURL, "http://") && os.Getenv("GHORG_INSECURE_BITBUCKET_CLIENT") != "true" {
			colorlog.PrintErrorAndExit("You are attempting to clone from an insecure Bitbucket instance. You must set GHORG_INSECURE_BITBUCKET_CLIENT environment variable to 'true' to proceed.")
		}

		if os.Getenv("GHORG_INSECURE_BITBUCKET_CLIENT") == "true" {
			tr := &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			}
			httpClient = &http.Client{Transport: tr}
			colorlog.PrintError("WARNING: USING AN INSECURE BITBUCKET CLIENT")
		}

		// Configured Bitbucket client for self-hosted instance

		return Bitbucket{
			Client:     nil, // Not using the Cloud client
			isServer:   true,
			serverURL:  baseURL,
			httpClient: httpClient,
			username:   user,
			password:   password,
			oauthToken: oAuth,
		}, nil
	}

	// For Bitbucket Cloud, use the existing go-bitbucket library
	var c *bitbucket.Client
	var useAPIToken bool

	if oAuth != "" {
		// OAuth bearer token takes precedence
		var err error
		c, err = bitbucket.NewOAuthbearerToken(oAuth)
		if err != nil {
			return nil, fmt.Errorf("failed to create OAuth bearer token client: %v", err)
		}
	} else if apiToken != "" {
		// New API Token authentication
		// For API calls, use email (or username as fallback) with the API token
		apiUser := apiEmail
		if apiUser == "" {
			apiUser = user // Fall back to username if email not provided
		}
		var err error
		c, err = bitbucket.NewBasicAuth(apiUser, apiToken)
		if err != nil {
			return nil, fmt.Errorf("failed to create API token client: %v", err)
		}
		useAPIToken = true
	} else {
		// Legacy App Password authentication
		colorlog.PrintError("WARNING: Bitbucket Cloud App Passwords are deprecated and will be permanently disabled on July 28, 2026. Migrate to API Tokens by setting GHORG_BITBUCKET_API_TOKEN and GHORG_BITBUCKET_API_EMAIL. See https://support.atlassian.com/bitbucket-cloud/docs/create-an-api-token/")
		var err error
		c, err = bitbucket.NewBasicAuth(user, password)
		if err != nil {
			return nil, fmt.Errorf("failed to create basic auth client: %v", err)
		}
	}

	return Bitbucket{
		Client:      c,
		isServer:    false,
		useAPIToken: useAPIToken,
		apiToken:    apiToken,
	}, nil
}

// Bitbucket Server API structures
type ServerRepository struct {
	Name    string         `json:"name"`
	Slug    string         `json:"slug"`
	Links   map[string]any `json:"links"`
	Project struct {
		Key string `json:"key"`
	} `json:"project"`
	// scmData is the repo object as returned by the API, see UnmarshalJSON
	scmData json.RawMessage
}

// UnmarshalJSON keeps the full repo object for Repo.SCMData since ServerRepository only decodes the fields ghorg uses
func (r *ServerRepository) UnmarshalJSON(data []byte) error {
	type serverRepository ServerRepository
	if err := json.Unmarshal(data, (*serverRepository)(r)); err != nil {
		return err
	}
	// scmData returns a copy, which is required since the decoder may reuse data after this returns
	r.scmData = scmData(json.RawMessage(data))
	return nil
}

type ServerProjectResponse struct {
	Values        []ServerRepository `json:"values"`
	Size          int                `json:"size"`
	IsLastPage    bool               `json:"isLastPage"`
	Start         int                `json:"start"`
	NextPageStart *int               `json:"nextPageStart"`
}

// serverPageLimit is the page size requested from Bitbucket Server. The server may enforce a smaller maximum
// (page.max.repositories, 1000 by default), so pagination never assumes this value was honored.
const serverPageLimit = 1000

// getServerProjectRepos gets repositories from a Bitbucket Server project
func (c Bitbucket) getServerProjectRepos(projectKey string) ([]Repo, error) {
	apiURL := strings.TrimSuffix(c.serverURL, "/") + fmt.Sprintf("/rest/api/1.0/projects/%s/repos", url.PathEscape(projectKey))
	repos, err := c.fetchAllServerRepos(apiURL)
	if err != nil {
		return nil, err
	}
	return c.filterServerRepos(repos), nil
}

// getServerUserRepos gets repositories visible to the user
func (c Bitbucket) getServerUserRepos(username string) ([]Repo, error) {
	apiURL := strings.TrimSuffix(c.serverURL, "/") + "/rest/api/1.0/repos"
	repos, err := c.fetchAllServerRepos(apiURL)
	if err != nil {
		return nil, err
	}
	return c.filterServerRepos(repos), nil
}

// fetchAllServerRepos follows Bitbucket Server's paged API until isLastPage is true. The response's size field is
// the number of values on the current page, not a total, and nextPageStart is the only reliable offset for the next
// page, so both are taken from the server instead of being computed.
func (c Bitbucket) fetchAllServerRepos(apiURL string) ([]ServerRepository, error) {
	var all []ServerRepository
	start := 0

	for {
		page, err := c.fetchServerPage(apiURL, start)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Values...)

		if page.IsLastPage {
			return all, nil
		}
		// Guard against a malformed response that would loop forever
		if page.NextPageStart == nil || *page.NextPageStart <= start {
			return nil, fmt.Errorf("bitbucket server returned an invalid nextPageStart after start=%d", start)
		}
		start = *page.NextPageStart
	}
}

func (c Bitbucket) fetchServerPage(apiURL string, start int) (*ServerProjectResponse, error) {
	req, err := http.NewRequest("GET", fmt.Sprintf("%s?start=%d&limit=%d", apiURL, start, serverPageLimit), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %v", err)
	}
	c.setServerAuth(req)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to make API request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var page ServerProjectResponse
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		return nil, fmt.Errorf("failed to decode API response: %v", err)
	}
	return &page, nil
}

// setServerAuth authenticates a Bitbucket Server API request
func (c Bitbucket) setServerAuth(req *http.Request) {
	if c.oauthToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.oauthToken)
		return
	}
	req.SetBasicAuth(c.username, c.password)
}

// filterServerRepos converts Bitbucket Server repo format to ghorg Repo format
func (c Bitbucket) filterServerRepos(repos []ServerRepository) []Repo {
	cloneData := []Repo{}
	// Starting to filter repositories from Bitbucket Server

	for _, repo := range repos {
		if repo.Links != nil && repo.Links["clone"] != nil {
			cloneLinks, ok := repo.Links["clone"].([]any)
			if !ok {
				continue
			}

			for _, linkInterface := range cloneLinks {
				link, ok := linkInterface.(map[string]any)
				if !ok {
					continue
				}

				href, ok := link["href"].(string)
				if !ok {
					continue
				}

				name, ok := link["name"].(string)
				if !ok {
					continue
				}

				r := Repo{
					Name:    repo.Name,
					Path:    fmt.Sprintf("%s/%s", repo.Project.Key, repo.Slug),
					URL:     href,
					SCMData: repo.scmData,
				}

				// Set clone branch to default (master/main)
				if os.Getenv("GHORG_BRANCH") == "" {
					r.CloneBranch = "master" // Default for Bitbucket Server
				} else {
					r.CloneBranch = os.Getenv("GHORG_BRANCH")
				}

				// Handle different protocol types with flexible matching
				cloneProtocol := os.Getenv("GHORG_CLONE_PROTOCOL")
				if cloneProtocol == "" {
					cloneProtocol = "https" // Default to HTTPS
				}

				// Processing clone link

				if cloneProtocol == "ssh" && name == "ssh" {
					r.CloneURL = ReplaceSSHHostname(href, os.Getenv("GHORG_SSH_HOSTNAME"))
					cloneData = append(cloneData, r)
					// Added SSH clone URL
				} else if cloneProtocol == "https" && (name == "http" || name == "https") {
					// For HTTPS with basic auth, embed credentials in URL
					r.CloneURL = c.addCredentialsToURL(href)
					cloneData = append(cloneData, r)
					// Added HTTPS clone URL
				}
			}
		}
	}

	// Filtering complete, repositories ready for cloning
	return cloneData
}

// addCredentialsToURL adds basic auth credentials to HTTPS URLs for cloning
func (c Bitbucket) addCredentialsToURL(cloneURL string) string {
	if c.username != "" && c.password != "" {
		// Insert credentials into HTTPS URL
		if strings.HasPrefix(cloneURL, "https://") {
			return strings.Replace(cloneURL, "https://", fmt.Sprintf("https://%s:%s@", c.username, c.password), 1)
		} else if strings.HasPrefix(cloneURL, "http://") {
			return strings.Replace(cloneURL, "http://", fmt.Sprintf("http://%s:%s@", c.username, c.password), 1)
		}
	}
	return cloneURL
}

func (c Bitbucket) filter(resp []bitbucket.Repository) (repoData []Repo, err error) {
	cloneData := []Repo{}

	for _, a := range resp {
		links := a.Links["clone"].([]any)
		for _, l := range links {
			link := l.(map[string]any)["href"]
			linkType := l.(map[string]any)["name"]

			if os.Getenv("GHORG_TOPICS") != "" {
				colorlog.PrintError("WARNING: Filtering by topics is not supported for Bitbucket SCM")
			}

			// Note: SCMData is intentionally not set for Bitbucket Cloud. go-bitbucket decodes repos into a struct
			// without JSON tags that drops fields like size, so marshaling it would give hooks Go style keys
			// (Full_name, Is_private) that do not match the Bitbucket API. Hooks would come to depend on those keys
			// and they would break if ghorg later switched to its own HTTP calls, so it is left nil.
			r := Repo{}
			r.Name = a.Name
			r.Path = a.Full_name
			if os.Getenv("GHORG_BRANCH") == "" {
				r.CloneBranch = a.Mainbranch.Name
			} else {
				r.CloneBranch = os.Getenv("GHORG_BRANCH")
			}

			if os.Getenv("GHORG_CLONE_PROTOCOL") == "ssh" && linkType == "ssh" {
				r.URL = link.(string)
				r.CloneURL = ReplaceSSHHostname(link.(string), os.Getenv("GHORG_SSH_HOSTNAME"))
				cloneData = append(cloneData, r)
			} else if os.Getenv("GHORG_CLONE_PROTOCOL") == "https" && linkType == "https" {
				r.URL = link.(string)
				r.CloneURL = link.(string)
				if os.Getenv("GHORG_BITBUCKET_OAUTH_TOKEN") != "" {
					// OAuth token - no credentials needed in URL, handled by git credential helper
				} else if c.useAPIToken {
					// API Token authentication - use special username x-bitbucket-api-token-auth
					r.CloneURL = insertAPITokenCredentialsIntoURL(r.CloneURL, c.apiToken)
				} else {
					// Legacy App Password authentication
					r.CloneURL = insertAppPasswordCredentialsIntoURL(r.CloneURL)
				}
				cloneData = append(cloneData, r)
			}
		}
	}

	return cloneData, nil
}

// insertAppPasswordCredentialsIntoURL inserts app password credentials into the clone URL
// Uses the format: https://username:app_password@bitbucket.org/...
func insertAppPasswordCredentialsIntoURL(url string) string {
	credentials := ":" + os.Getenv("GHORG_BITBUCKET_APP_PASSWORD") + "@"
	urlWithCredentials := strings.Replace(url, "@", credentials, 1)

	return urlWithCredentials
}

// insertAPITokenCredentialsIntoURL inserts API token credentials into the clone URL
// Uses the special username x-bitbucket-api-token-auth as per Bitbucket's API token documentation
// Format: https://x-bitbucket-api-token-auth:api_token@bitbucket.org/...
func insertAPITokenCredentialsIntoURL(cloneURL string, apiToken string) string {
	// Bitbucket Cloud clone URLs are in the format: https://username@bitbucket.org/workspace/repo.git
	// We need to replace username@ with x-bitbucket-api-token-auth:token@
	if strings.HasPrefix(cloneURL, "https://") {
		// Find the @ symbol that separates username from host
		atIndex := strings.Index(cloneURL[8:], "@") // Skip "https://"
		if atIndex != -1 {
			// Replace everything between https:// and @ with the API token credentials
			return "https://x-bitbucket-api-token-auth:" + apiToken + cloneURL[8+atIndex:]
		}
		// If no @ found, insert credentials after https://
		return strings.Replace(cloneURL, "https://", "https://x-bitbucket-api-token-auth:"+apiToken+"@", 1)
	}
	return cloneURL
}
