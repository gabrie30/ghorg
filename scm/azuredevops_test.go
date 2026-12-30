package scm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func setupAzureDevOps() (client AzureDevOps, mux *http.ServeMux, teardown func()) {
	mux = http.NewServeMux()
	server := httptest.NewServer(mux)
	client = AzureDevOps{Client: server.Client(), Token: "test-pat", BaseURL: server.URL}
	return client, mux, server.Close
}

func TestAzureDevOpsGetOrgRepos(t *testing.T) {
	client, mux, teardown := setupAzureDevOps()
	defer teardown()

	t.Setenv("GHORG_CLONE_PROTOCOL", "https")
	t.Setenv("GHORG_BRANCH", "")

	mux.HandleFunc("/contoso/_apis/git/repositories", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "" || pass != "test-pat" {
			t.Errorf("basic auth = %q %q %v, want empty user and the PAT", user, pass, ok)
		}
		if got := r.URL.Query().Get("api-version"); got != "7.0" {
			t.Errorf("api-version = %q, want 7.0", got)
		}
		_, _ = fmt.Fprint(w, `{
			"value": [
				{"name":"app","remoteUrl":"https://dev.azure.com/contoso/Platform/_git/app","sshUrl":"git@ssh.dev.azure.com:v3/contoso/Platform/app","webUrl":"https://dev.azure.com/contoso/Platform/_git/app","defaultBranch":"refs/heads/main","project":{"name":"Platform"}},
				{"name":"old","remoteUrl":"https://dev.azure.com/contoso/Platform/_git/old","webUrl":"https://dev.azure.com/contoso/Platform/_git/old","isDisabled":true,"project":{"name":"Platform"}},
				{"name":"forked","remoteUrl":"https://dev.azure.com/contoso/Platform/_git/forked","webUrl":"https://dev.azure.com/contoso/Platform/_git/forked","isFork":true,"project":{"name":"Platform"}}
			]
		}`)
	})

	repos, err := client.GetOrgRepos("contoso")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 {
		t.Fatalf("got %d repos, want the disabled one left out and the fork kept: %+v", len(repos), repos)
	}
	if repos[0].Name != "app" || repos[0].Path != "Platform/app" || repos[0].CloneBranch != "main" {
		t.Errorf("repo = %+v", repos[0])
	}
	if repos[0].URL != "https://dev.azure.com/contoso/Platform/_git/app" {
		t.Errorf("URL = %q, want it without the token", repos[0].URL)
	}
	if repos[0].CloneURL != "https://pat:test-pat@dev.azure.com/contoso/Platform/_git/app" {
		t.Errorf("CloneURL = %q", repos[0].CloneURL)
	}

	t.Setenv("GHORG_SKIP_FORKS", "true")
	skipped, err := client.GetOrgRepos("contoso")
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 || skipped[0].Name != "app" {
		t.Fatalf("forks should be left out with --skip-forks, got %+v", skipped)
	}
}

func TestAzureDevOpsGetUserReposIsOneProject(t *testing.T) {
	client, mux, teardown := setupAzureDevOps()
	defer teardown()

	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")
	t.Setenv("GHORG_SSH_HOSTNAME", "ado")

	mux.HandleFunc("/contoso/Platform/_apis/git/repositories", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{
			"value": [
				{"name":"app","remoteUrl":"https://dev.azure.com/contoso/Platform/_git/app","sshUrl":"git@ssh.dev.azure.com:v3/contoso/Platform/app","defaultBranch":"refs/heads/develop","project":{"name":"Platform"}}
			]
		}`)
	})

	repos, err := client.GetUserRepos("contoso/Platform")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].CloneBranch != "develop" {
		t.Fatalf("repos = %+v", repos)
	}
	if repos[0].CloneURL != "git@ado:v3/contoso/Platform/app" {
		t.Errorf("CloneURL = %q", repos[0].CloneURL)
	}

	if _, err := client.GetUserRepos("contoso"); err == nil {
		t.Fatal("an org without a project was accepted")
	}
}
