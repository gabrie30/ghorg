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
		if got := r.URL.Query().Get("api-version"); got != "7.1" {
			t.Errorf("api-version = %q, want 7.1", got)
		}
		_, _ = fmt.Fprint(w, `{
			"value": [
				{"name":"app","remoteUrl":"https://dev.azure.com/contoso/Platform/_git/app","sshUrl":"git@ssh.dev.azure.com:v3/contoso/Platform/app","webUrl":"https://dev.azure.com/contoso/Platform/_git/app","defaultBranch":"refs/heads/main","project":{"name":"Platform"}},
				{"name":"old","remoteUrl":"https://dev.azure.com/contoso/Platform/_git/old","webUrl":"https://dev.azure.com/contoso/Platform/_git/old","isDisabled":true,"project":{"name":"Platform"}}
			]
		}`)
	})

	repos, err := client.GetOrgRepos("contoso")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 {
		t.Fatalf("got %d repos, want the disabled one left out: %+v", len(repos), repos)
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

func TestAzureDevOpsContinuation(t *testing.T) {
	client, mux, teardown := setupAzureDevOps()
	defer teardown()
	t.Setenv("GHORG_CLONE_PROTOCOL", "https")

	pages := 0
	mux.HandleFunc("/contoso/_apis/git/repositories", func(w http.ResponseWriter, r *http.Request) {
		pages++
		if r.URL.Query().Get("continuationToken") == "" {
			w.Header().Set("X-Ms-Continuationtoken", "page-2")
			_, _ = fmt.Fprint(w, `{"value":[{"name":"one","remoteUrl":"https://dev.azure.com/contoso/P/_git/one","project":{"name":"P"}}]}`)
			return
		}
		if got := r.URL.Query().Get("continuationToken"); got != "page-2" {
			t.Errorf("continuationToken = %q", got)
		}
		_, _ = fmt.Fprint(w, `{"value":[{"name":"two","remoteUrl":"https://dev.azure.com/contoso/P/_git/two","project":{"name":"P"}}]}`)
	})

	repos, err := client.GetOrgRepos("contoso")
	if err != nil {
		t.Fatal(err)
	}
	if pages != 2 || len(repos) != 2 || repos[1].Name != "two" {
		t.Fatalf("pages %d repos %+v", pages, repos)
	}
}
