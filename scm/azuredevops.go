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
)

// compile-time assertion that AzureDevOps implements the Client interface
var _ Client = AzureDevOps{}

func init() {
	registerClient(AzureDevOps{})
}

// AzureDevOps lists Git repositories on Azure DevOps Services or Azure DevOps Server.
type AzureDevOps struct {
	Client  *http.Client
	Token   string
	BaseURL string
}

func (AzureDevOps) GetType() string {
	return "azuredevops"
}

// GetOrgRepos lists every Git repository in an Azure DevOps organization.
func (c AzureDevOps) GetOrgRepos(targetOrg string) ([]Repo, error) {
	return c.listRepos(targetOrg, "")
}

// GetUserRepos lists the Git repositories of one project. The argument is org/project.
func (c AzureDevOps) GetUserRepos(target string) ([]Repo, error) {
	org, project, ok := strings.Cut(target, "/")
	if !ok || org == "" || project == "" || strings.Contains(project, "/") {
		return nil, fmt.Errorf("azure devops --clone-type=user expects org/project, got %q", target)
	}
	return c.listRepos(org, project)
}

func (c AzureDevOps) listRepos(org, project string) ([]Repo, error) {
	spinningSpinner.Start()
	defer spinningSpinner.Stop()

	return c.query(org, project)
}

// NewClient creates an Azure DevOps client. Cloud defaults to https://dev.azure.com.
func (AzureDevOps) NewClient() (Client, error) {
	baseURL := strings.TrimRight(os.Getenv("GHORG_SCM_BASE_URL"), "/")
	token := os.Getenv("GHORG_AZUREDEVOPS_TOKEN")
	if baseURL == "" {
		baseURL = "https://dev.azure.com"
	}

	if strings.HasPrefix(baseURL, "http://") && os.Getenv("GHORG_INSECURE_AZUREDEVOPS_CLIENT") != "true" {
		colorlog.PrintErrorAndExit("You are attempting clone from an insecure azure devops instance. You must set the (--insecure-azuredevops-client) flag to proceed.")
	}

	var hc *http.Client
	if os.Getenv("GHORG_INSECURE_AZUREDEVOPS_CLIENT") == "true" {
		defaultTransport := http.DefaultTransport.(*http.Transport)
		hc = &http.Client{Transport: &http.Transport{
			Proxy:                 defaultTransport.Proxy,
			DialContext:           defaultTransport.DialContext,
			MaxIdleConns:          defaultTransport.MaxIdleConns,
			IdleConnTimeout:       defaultTransport.IdleConnTimeout,
			ExpectContinueTimeout: defaultTransport.ExpectContinueTimeout,
			TLSHandshakeTimeout:   defaultTransport.TLSHandshakeTimeout,
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
		}}
		colorlog.PrintError("WARNING: USING AN INSECURE AZURE DEVOPS CLIENT")
	} else {
		hc = &http.Client{}
	}

	return AzureDevOps{Client: hc, Token: token, BaseURL: baseURL}, nil
}

type azureRepo struct {
	Name          string `json:"name"`
	RemoteURL     string `json:"remoteUrl"`
	SSHURL        string `json:"sshUrl"`
	WebURL        string `json:"webUrl"`
	DefaultBranch string `json:"defaultBranch"`
	IsDisabled    bool   `json:"isDisabled"`
	IsFork        bool   `json:"isFork"`
	Project       struct {
		Name string `json:"name"`
	} `json:"project"`
}

func (c AzureDevOps) query(org, project string) ([]Repo, error) {
	scope := url.PathEscape(org)
	if project != "" {
		scope = scope + "/" + url.PathEscape(project)
	}
	// 7.0 is the newest version Azure DevOps Server 2022 speaks. Services accepts it too.
	endpoint := fmt.Sprintf("%s/%s/_apis/git/repositories?api-version=7.0", c.BaseURL, scope)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("", c.Token)
	req.Header.Set("Accept", "application/json")

	res, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		return nil, fmt.Errorf("unexpected response code %d from azure devops: %q", res.StatusCode, string(body))
	}

	var response struct {
		Value []azureRepo `json:"value"`
	}
	if err := json.NewDecoder(res.Body).Decode(&response); err != nil {
		return nil, err
	}

	return c.filter(response.Value), nil
}

func (c AzureDevOps) filter(repos []azureRepo) []Repo {
	out := make([]Repo, 0, len(repos))
	for _, rp := range repos {
		if rp.IsDisabled {
			msg := fmt.Sprintf("Skipping disabled repo: %s/%s", rp.Project.Name, rp.Name)
			if os.Getenv("GHORG_PRUNE") == "true" {
				msg += ". --prune removes its local clone"
			}
			colorlog.PrintInfo(msg)
			continue
		}
		if os.Getenv("GHORG_SKIP_FORKS") == "true" && rp.IsFork {
			continue
		}

		r := Repo{}
		r.Name = rp.Name
		r.Path = rp.Project.Name + "/" + rp.Name
		r.SCMData = scmData(rp)

		branch := strings.TrimPrefix(rp.DefaultBranch, "refs/heads/")
		if os.Getenv("GHORG_BRANCH") != "" {
			branch = os.Getenv("GHORG_BRANCH")
		}
		if branch == "" {
			branch = "main"
		}
		r.CloneBranch = branch

		web := rp.WebURL
		if web == "" {
			web = rp.RemoteURL
		}
		if os.Getenv("GHORG_CLONE_PROTOCOL") == "https" {
			r.URL = web
			r.CloneURL = c.addTokenToHTTPSCloneURL(rp.RemoteURL)
		} else {
			r.URL = rp.SSHURL
			r.CloneURL = ReplaceSSHHostname(rp.SSHURL, os.Getenv("GHORG_SSH_HOSTNAME"))
		}
		out = append(out, r)
	}
	return out
}

// addTokenToHTTPSCloneURL puts the PAT in the clone URL. Azure DevOps accepts any username with the PAT as the password.
func (c AzureDevOps) addTokenToHTTPSCloneURL(raw string) string {
	if c.Token == "" || raw == "" {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	parsed.User = url.UserPassword("pat", c.Token)
	return parsed.String()
}
