package scm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// phorgeTestURI is one entry of the uris attachment, as diffusion.repository.search returns it
type phorgeTestURI struct {
	uri        string
	io         string
	display    string
	identifier string
	disabled   bool
}

func (u phorgeTestURI) json() map[string]any {
	// The remote of an observed repo and mirrors are not builtin, their builtin fields are null
	var identifier, protocol any
	if u.identifier != "" {
		identifier = u.identifier
		protocol = strings.SplitN(u.uri, ":", 2)[0]
	}
	return map[string]any{
		"type": "RURI",
		"fields": map[string]any{
			"uri":      map[string]any{"effective": u.uri, "display": u.uri},
			"io":       map[string]any{"effective": u.io},
			"display":  map[string]any{"effective": u.display},
			"disabled": u.disabled,
			"builtin":  map[string]any{"protocol": protocol, "identifier": identifier},
		},
	}
}

// phorgeTestRepo builds a repo with the fields of a real diffusion.repository.search answer that
// ghorg reads. shortName and callsign are null when empty, as they are in Phorge.
type phorgeTestRepo struct {
	id            int
	name          string
	shortName     string
	callsign      string
	vcs           string
	status        string
	defaultBranch string
	isImporting   bool
	uris          []phorgeTestURI
}

func (r phorgeTestRepo) json() map[string]any {
	nullable := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	if r.vcs == "" {
		r.vcs = "git"
	}
	if r.status == "" {
		r.status = "active"
	}
	if r.defaultBranch == "" {
		r.defaultBranch = "master"
	}

	uris := []map[string]any{}
	for _, u := range r.uris {
		uris = append(uris, u.json())
	}

	return map[string]any{
		"id":   r.id,
		"type": "REPO",
		"phid": fmt.Sprintf("PHID-REPO-%020d", r.id),
		"fields": map[string]any{
			"name":          r.name,
			"vcs":           r.vcs,
			"callsign":      nullable(r.callsign),
			"shortName":     nullable(r.shortName),
			"status":        r.status,
			"isHosted":      true,
			"isImporting":   r.isImporting,
			"defaultBranch": r.defaultBranch,
			"browseUri":     fmt.Sprintf("https://phorge.example.com/diffusion/%d/", r.id),
			"policy":        map[string]any{"view": "users"},
		},
		"attachments": map[string]any{
			"uris":     map[string]any{"uris": uris},
			"projects": map[string]any{"projectPHIDs": []string{}},
		},
	}
}

// phorgeBuiltinURIs returns the URIs Phorge serves a repo on over ssh and http: by id always, and by
// short name when it has one, which is then the one displayed.
func phorgeBuiltinURIs(id int, shortName string, cloneName string) []phorgeTestURI {
	var uris []phorgeTestURI
	for _, base := range []string{"ssh://git@phorge.example.com:2222", "https://phorge.example.com"} {
		idDisplay := "always"
		if shortName != "" {
			idDisplay = "never"
			uris = append(uris, phorgeTestURI{uri: fmt.Sprintf("%s/source/%s.git", base, shortName), io: "readwrite", display: "always", identifier: "shortname"})
		}
		uris = append(uris, phorgeTestURI{uri: fmt.Sprintf("%s/diffusion/%d/%s.git", base, id, cloneName), io: "readwrite", display: idDisplay, identifier: "id"})
	}
	return uris
}

func phorgeConduitResult(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"result": result, "error_code": nil, "error_info": nil})
}

func phorgeSearchResult(repos []phorgeTestRepo, after any) map[string]any {
	data := []map[string]any{}
	for _, r := range repos {
		data = append(data, r.json())
	}
	return map[string]any{
		"data":   data,
		"cursor": map[string]any{"limit": 100, "after": after, "before": nil, "order": nil},
	}
}

// newPhorgeTestServer serves repos from diffusion.repository.search in one page, and the project
// "development" from project.search. requests receives the form of every call.
func newPhorgeTestServer(t *testing.T, repos []phorgeTestRepo, requests *[]url.Values) (*httptest.Server, Phorge) {
	t.Helper()

	mux := http.NewServeMux()
	record := func(r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("could not parse form: %v", err)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Errorf("expected a form encoded request, got Content-Type %q", got)
		}
		if requests != nil {
			*requests = append(*requests, r.PostForm)
		}
	}
	mux.HandleFunc("/api/diffusion.repository.search", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		phorgeConduitResult(w, phorgeSearchResult(repos, nil))
	})
	mux.HandleFunc("/api/project.search", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		data := []map[string]any{}
		if strings.EqualFold(r.PostForm.Get("constraints[slugs][0]"), "development") {
			data = append(data, map[string]any{"id": 12, "phid": "PHID-PROJ-development"})
		}
		phorgeConduitResult(w, map[string]any{"data": data})
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server, Phorge{Client: server.Client(), BaseURL: server.URL, Token: "api-testtoken"}
}

// setPhorgeTestEnv clears the settings the provider reads, so the developer's own do not leak in
func setPhorgeTestEnv(t *testing.T, protocol string) {
	t.Helper()
	t.Setenv("GHORG_CLONE_PROTOCOL", protocol)
	t.Setenv("GHORG_BRANCH", "")
	t.Setenv("GHORG_SSH_HOSTNAME", "")
	t.Setenv("GHORG_SKIP_ARCHIVED", "")
	t.Setenv("GHORG_PRUNE", "")
	t.Setenv("GHORG_INCLUDE_SCM_DATA", "")
	t.Setenv("GHORG_REPO_FILTER_HOOK", "")
}

func TestPhorgeGetType(t *testing.T) {
	if got := (Phorge{}).GetType(); got != "phorge" {
		t.Errorf("Expected type 'phorge', got '%s'", got)
	}
}

func TestPhorgeGetOrgRepos_AllRepos(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	var requests []url.Values
	_, client := newPhorgeTestServer(t, []phorgeTestRepo{
		{id: 1, name: "GUNNAR Firmware", shortName: "gunnar-firmware", callsign: "GUNNAR", defaultBranch: "main", uris: phorgeBuiltinURIs(1, "gunnar-firmware", "gunnar-firmware")},
		{id: 2, name: "No Short Name", uris: phorgeBuiltinURIs(2, "", "no-short-name")},
	}, &requests)

	repos, err := client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	if len(requests) != 1 {
		t.Fatalf("Expected 1 api call, the repo search without a project lookup, got %d", len(requests))
	}
	rq := requests[0]
	if got := rq.Get("api.token"); got != "api-testtoken" {
		t.Errorf("Expected the token to be sent as api.token, got %q", got)
	}
	if got := rq.Get("attachments[uris]"); got != "1" {
		t.Errorf("Expected the uris attachment to be requested, got %q", got)
	}
	if got := rq.Get("limit"); got != "100" {
		t.Errorf("Expected a page size of 100, got %q", got)
	}
	if _, ok := rq["constraints[projects][0]"]; ok {
		t.Errorf("Expected no project constraint for all-repos")
	}

	if len(repos) != 2 {
		t.Fatalf("Expected 2 repos, got %d", len(repos))
	}

	want := Repo{
		ID:          "1",
		Name:        "gunnar-firmware",
		Path:        "gunnar-firmware",
		URL:         "ssh://git@phorge.example.com:2222/source/gunnar-firmware.git",
		CloneURL:    "ssh://git@phorge.example.com:2222/source/gunnar-firmware.git",
		CloneBranch: "main",
	}
	if got := repos[0]; got.ID != want.ID || got.Name != want.Name || got.Path != want.Path || got.URL != want.URL || got.CloneURL != want.CloneURL || got.CloneBranch != want.CloneBranch {
		t.Errorf("Expected %+v, got %+v", want, got)
	}
	if repos[0].SCMData != nil {
		t.Errorf("Expected no scm data unless asked for")
	}

	// Without a short name the repo is served by id, and named as Phorge names it in that uri
	if got, want := repos[1].CloneURL, "ssh://git@phorge.example.com:2222/diffusion/2/no-short-name.git"; got != want {
		t.Errorf("Expected clone url %q, got %q", want, got)
	}
	if got, want := repos[1].Name, "no-short-name-R2"; got != want {
		t.Errorf("Expected name %q, got %q", want, got)
	}
}

func TestPhorgeGetOrgRepos_HTTPS(t *testing.T) {
	setPhorgeTestEnv(t, "https")

	_, client := newPhorgeTestServer(t, []phorgeTestRepo{
		{id: 1, name: "GUNNAR Firmware", shortName: "gunnar-firmware", uris: phorgeBuiltinURIs(1, "gunnar-firmware", "gunnar-firmware")},
	}, nil)

	repos, err := client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}
	if len(repos) != 1 {
		t.Fatalf("Expected 1 repo, got %d", len(repos))
	}

	// The conduit token is not a git password, so it must not end up in the clone url
	want := "https://phorge.example.com/source/gunnar-firmware.git"
	if repos[0].CloneURL != want {
		t.Errorf("Expected clone url %q, got %q", want, repos[0].CloneURL)
	}
	if strings.Contains(repos[0].CloneURL, client.Token) {
		t.Errorf("Expected no token in the clone url, got %q", repos[0].CloneURL)
	}
}

func TestPhorgeGetOrgRepos_Project(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	for _, target := range []string{"development", "Development", "#development"} {
		t.Run(target, func(t *testing.T) {
			var requests []url.Values
			_, client := newPhorgeTestServer(t, []phorgeTestRepo{
				{id: 1, name: "GUNNAR Firmware", shortName: "gunnar-firmware", uris: phorgeBuiltinURIs(1, "gunnar-firmware", "gunnar-firmware")},
			}, &requests)

			repos, err := client.GetOrgRepos(target)
			if err != nil {
				t.Fatalf("GetOrgRepos failed: %v", err)
			}
			if len(repos) != 1 {
				t.Fatalf("Expected 1 repo, got %d", len(repos))
			}

			if len(requests) != 2 {
				t.Fatalf("Expected a project lookup and a repo search, got %d api calls", len(requests))
			}
			if got, want := requests[0].Get("constraints[slugs][0]"), strings.TrimPrefix(target, "#"); got != want {
				t.Errorf("Expected the project to be looked up by the hashtag %q, got %q", want, got)
			}
			if got := requests[1].Get("constraints[projects][0]"); got != "PHID-PROJ-development" {
				t.Errorf("Expected repos to be searched by the project's phid, got %q", got)
			}
		})
	}
}

func TestPhorgeGetOrgRepos_UnknownProject(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	var requests []url.Values
	_, client := newPhorgeTestServer(t, nil, &requests)

	_, err := client.GetOrgRepos("no-such-project")
	if err == nil {
		t.Fatal("Expected an error for a project that does not exist")
	}
	if !strings.Contains(err.Error(), `"no-such-project"`) || !strings.Contains(err.Error(), "all-repos") {
		t.Errorf("Expected the error to name the project and the all-repos target, got: %v", err)
	}
	// Searching repos by an unknown project finds nothing, which would look like an empty project
	if len(requests) != 1 {
		t.Errorf("Expected no repo search after a failed project lookup, got %d api calls", len(requests))
	}
}

func TestPhorgeGetUserRepos(t *testing.T) {
	_, err := Phorge{}.GetUserRepos("someone")
	if err == nil {
		t.Fatal("Expected an error, phorge repos are not owned by users")
	}
	if !strings.Contains(err.Error(), "--clone-type=user") {
		t.Errorf("Expected the error to name the unsupported flag, got: %v", err)
	}
}

func TestPhorgePagination(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	pages := map[string]struct {
		repos []phorgeTestRepo
		after any
	}{
		// Phorge answers with the cursor as a string, a number is accepted too
		"":  {[]phorgeTestRepo{{id: 3, name: "three", shortName: "three", uris: phorgeBuiltinURIs(3, "three", "three")}}, "3"},
		"3": {[]phorgeTestRepo{{id: 2, name: "two", shortName: "two", uris: phorgeBuiltinURIs(2, "two", "two")}}, 2},
		"2": {[]phorgeTestRepo{{id: 1, name: "one", shortName: "one", uris: phorgeBuiltinURIs(1, "one", "one")}}, nil},
	}

	var afters []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/diffusion.repository.search", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		after := r.PostForm.Get("after")
		afters = append(afters, after)
		page, ok := pages[after]
		if !ok {
			t.Errorf("Unexpected cursor %q", after)
		}
		phorgeConduitResult(w, phorgeSearchResult(page.repos, page.after))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := Phorge{Client: server.Client(), BaseURL: server.URL, Token: "api-testtoken"}
	repos, err := client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	if got := strings.Join(afters, ","); got != ",3,2" {
		t.Errorf("Expected three pages fetched with the cursors '', '3' and '2', got %q", got)
	}
	var names []string
	for _, r := range repos {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ","); got != "three,two,one" {
		t.Errorf("Expected the repos of all pages, got %q", got)
	}
}

func TestPhorgeFilter(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	_, client := newPhorgeTestServer(t, []phorgeTestRepo{
		{id: 1, name: "Active", shortName: "active", uris: phorgeBuiltinURIs(1, "active", "active")},
		// Phorge does not serve inactive repos, so cloning one can only fail
		{id: 2, name: "Inactive", shortName: "inactive", status: "inactive", uris: phorgeBuiltinURIs(2, "inactive", "inactive")},
		{id: 3, name: "Mercurial", shortName: "mercurial", vcs: "hg", uris: phorgeBuiltinURIs(3, "mercurial", "mercurial")},
		{id: 4, name: "Subversion", shortName: "subversion", vcs: "svn", uris: phorgeBuiltinURIs(4, "subversion", "subversion")},
		// Phorge serves a repo while it imports it, so it is not left out
		{id: 5, name: "Importing", shortName: "importing", isImporting: true, uris: phorgeBuiltinURIs(5, "importing", "importing")},
	}, nil)

	repos, err := client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}
	if len(repos) != 2 || repos[0].Name != "active" || repos[1].Name != "importing" {
		t.Errorf("Expected only the active git repos, got %+v", repos)
	}

	// Inactive repos are left out whatever the setting says
	t.Setenv("GHORG_SKIP_ARCHIVED", "false")
	repos, err = client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}
	if len(repos) != 2 {
		t.Errorf("Expected the inactive repo to be left out without GHORG_SKIP_ARCHIVED too, got %+v", repos)
	}
}

func TestPhorgeBranch(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	_, client := newPhorgeTestServer(t, []phorgeTestRepo{
		{id: 1, name: "Trunk", shortName: "trunk", defaultBranch: "trunk", uris: phorgeBuiltinURIs(1, "trunk", "trunk")},
	}, nil)

	repos, err := client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}
	if got := repos[0].CloneBranch; got != "trunk" {
		t.Errorf("Expected the repo's default branch, got %q", got)
	}

	t.Setenv("GHORG_BRANCH", "release")
	repos, err = client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}
	if got := repos[0].CloneBranch; got != "release" {
		t.Errorf("Expected GHORG_BRANCH to win, got %q", got)
	}
}

func TestPhorgeNoCloneURIForProtocol(t *testing.T) {
	sshOnly := func(id int, name string) phorgeTestRepo {
		return phorgeTestRepo{id: id, name: name, shortName: name, uris: []phorgeTestURI{
			{uri: fmt.Sprintf("ssh://git@phorge.example.com/source/%s.git", name), io: "readwrite", display: "always", identifier: "shortname"},
		}}
	}

	t.Run("no repo can be cloned", func(t *testing.T) {
		setPhorgeTestEnv(t, "https")
		_, client := newPhorgeTestServer(t, []phorgeTestRepo{sshOnly(1, "one"), sshOnly(2, "two")}, nil)

		_, err := client.GetOrgRepos("all-repos")
		if err == nil {
			t.Fatal("Expected an error when no repo is served over the protocol")
		}
		if !strings.Contains(err.Error(), "--protocol=ssh") {
			t.Errorf("Expected the error to point to --protocol=ssh, got: %v", err)
		}
	})

	t.Run("some repos can be cloned", func(t *testing.T) {
		setPhorgeTestEnv(t, "https")
		_, client := newPhorgeTestServer(t, []phorgeTestRepo{
			sshOnly(1, "one"),
			{id: 2, name: "two", shortName: "two", uris: phorgeBuiltinURIs(2, "two", "two")},
		}, nil)

		repos, err := client.GetOrgRepos("all-repos")
		if err != nil {
			t.Fatalf("GetOrgRepos failed: %v", err)
		}
		if len(repos) != 1 || repos[0].Name != "two" {
			t.Errorf("Expected only the repo served over https, got %+v", repos)
		}
	})

	t.Run("some repos can be cloned and prune is on", func(t *testing.T) {
		setPhorgeTestEnv(t, "https")
		t.Setenv("GHORG_PRUNE", "true")
		_, client := newPhorgeTestServer(t, []phorgeTestRepo{
			sshOnly(1, "one"),
			{id: 2, name: "two", shortName: "two", uris: phorgeBuiltinURIs(2, "two", "two")},
		}, nil)

		// The clone of repo one, made over ssh, would be pruned as if the repo was gone
		_, err := client.GetOrgRepos("all-repos")
		if err == nil {
			t.Fatal("Expected an error instead of leaving out a repo that prune would then remove")
		}
		if !strings.Contains(err.Error(), "--prune") || !strings.Contains(err.Error(), "R1 one") {
			t.Errorf("Expected the error to name --prune and the repo, got: %v", err)
		}
	})
}

func TestPhorgeCloneURI(t *testing.T) {
	tests := []struct {
		name     string
		uris     []phorgeTestURI
		protocol string
		want     string
		wantNone bool
	}{
		{
			name: "displayed uri wins over the order of the list",
			uris: []phorgeTestURI{
				{uri: "ssh://git@h/diffusion/1/r.git", io: "readwrite", display: "never", identifier: "id"},
				{uri: "ssh://git@h/source/r.git", io: "readwrite", display: "always", identifier: "shortname"},
				{uri: "ssh://git@h/diffusion/R/r.git", io: "readwrite", display: "never", identifier: "callsign"},
			},
			protocol: "ssh",
			want:     "ssh://git@h/source/r.git",
		},
		{
			name: "short name, then callsign, then id when none is displayed",
			uris: []phorgeTestURI{
				{uri: "ssh://git@h/diffusion/1/r.git", io: "read", display: "never", identifier: "id"},
				{uri: "ssh://git@h/diffusion/R/r.git", io: "read", display: "never", identifier: "callsign"},
			},
			protocol: "ssh",
			want:     "ssh://git@h/diffusion/R/r.git",
		},
		{
			name: "http and https uris are both the https protocol",
			uris: []phorgeTestURI{
				{uri: "ssh://git@h/source/r.git", io: "readwrite", display: "always", identifier: "shortname"},
				{uri: "http://h/source/r.git", io: "readwrite", display: "always", identifier: "shortname"},
			},
			protocol: "https",
			want:     "http://h/source/r.git",
		},
		{
			name: "an observed repo is cloned from phorge, not from the remote it observes",
			uris: []phorgeTestURI{
				{uri: "https://github.com/example/r.git", io: "observe", display: "always"},
				{uri: "https://h/source/r.git", io: "read", display: "never", identifier: "shortname"},
			},
			protocol: "https",
			want:     "https://h/source/r.git",
		},
		{
			name: "mirrors, disabled uris and uris phorge does no io on are not clone uris",
			uris: []phorgeTestURI{
				{uri: "ssh://git@mirror.example.com/r.git", io: "mirror", display: "never"},
				{uri: "ssh://git@h/source/r.git", io: "readwrite", display: "always", identifier: "shortname", disabled: true},
				{uri: "ssh://git@h/diffusion/1/r.git", io: "none", display: "never", identifier: "id"},
			},
			protocol: "ssh",
			wantNone: true,
		},
		{
			name: "a uri phorge does not serve is not used even when it is readable",
			uris: []phorgeTestURI{
				{uri: "git@example.invalid:group/r.git", io: "read", display: "always"},
			},
			protocol: "ssh",
			wantNone: true,
		},
		{
			name:     "no uris",
			protocol: "ssh",
			wantNone: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Through json, as the uris arrive from the api
			var raw []map[string]any
			for _, u := range tt.uris {
				raw = append(raw, u.json())
			}
			data, err := json.Marshal(raw)
			if err != nil {
				t.Fatal(err)
			}
			var uris []phorgeURI
			if err := json.Unmarshal(data, &uris); err != nil {
				t.Fatal(err)
			}

			got, ok := phorgeCloneURI(uris, tt.protocol)
			if ok == tt.wantNone {
				t.Fatalf("Expected a clone uri to be found: %v, got %q", !tt.wantNone, got)
			}
			if got != tt.want {
				t.Errorf("Expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestPhorgeURIProtocol(t *testing.T) {
	tests := map[string]string{
		"ssh://git@phorge.example.com:2222/source/r.git": "ssh",
		"SSH://git@phorge.example.com/source/r.git":      "ssh",
		"git@phorge.example.com:source/r.git":            "ssh",
		"https://phorge.example.com/source/r.git":        "https",
		"http://phorge.example.com/source/r.git":         "https",
		"git://phorge.example.com/source/r.git":          "",
		"file:///var/repo/r":                             "",
		"/var/repo/r":                                    "",
	}
	for uri, want := range tests {
		if got := phorgeURIProtocol(uri); got != want {
			t.Errorf("phorgeURIProtocol(%q) = %q, expected %q", uri, got, want)
		}
	}
}

func TestPhorgeRepoNames(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	dupOne := phorgeTestRepo{id: 12, name: "Dup Name", uris: phorgeBuiltinURIs(12, "", "dup-name")}
	dupTwo := phorgeTestRepo{id: 13, name: "Dup Name", uris: phorgeBuiltinURIs(13, "", "dup-name")}

	_, client := newPhorgeTestServer(t, []phorgeTestRepo{
		// Display names are not unique, the monogram keeps repos without a short name apart
		dupOne,
		dupTwo,
		// Also from a repo whose short name is the same as their name
		{id: 14, name: "Tools", shortName: "tools", uris: phorgeBuiltinURIs(14, "tools", "tools")},
		{id: 15, name: "Tools", uris: phorgeBuiltinURIs(15, "", "tools")},
		// Phorge puts no name in the uri of a repo whose display name has no usable characters
		{id: 18, name: "???", callsign: "QQQ", uris: []phorgeTestURI{{uri: "ssh://git@phorge.example.com/diffusion/QQQ/", io: "readwrite", display: "always", identifier: "callsign"}}},
		{id: 19, name: "???", uris: []phorgeTestURI{{uri: "ssh://git@phorge.example.com/diffusion/19/", io: "readwrite", display: "always", identifier: "id"}}},
	}, nil)

	repos, err := client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	want := []string{"dup-name-R12", "dup-name-R13", "tools", "tools-R15", "R18", "R19"}
	if len(repos) != len(want) {
		t.Fatalf("Expected %d repos, got %d", len(want), len(repos))
	}
	for i, r := range repos {
		if r.Name != want[i] {
			t.Errorf("Expected repo %s to be named %q, got %q", r.ID, want[i], r.Name)
		}
		if r.Path != r.Name {
			t.Errorf("Expected the path of repo %s to follow its name %q, got %q", r.ID, r.Name, r.Path)
		}
	}

	// The name of a repo must not depend on which other repos are listed, or its clone would move
	// when a repo with the same name is created, deactivated or left out of a project
	_, client = newPhorgeTestServer(t, []phorgeTestRepo{dupTwo}, nil)
	repos, err = client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}
	if len(repos) != 1 || repos[0].Name != "dup-name-R13" {
		t.Errorf("Expected the repo to keep the name dup-name-R13 when listed alone, got %+v", repos)
	}
}

func TestPhorgeSSHHostname(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		hostname string
		want     string
	}{
		{"port is kept", "ssh://git@phorge.example.com:2222/source/r.git", "my-phorge", "ssh://git@my-phorge:2222/source/r.git"},
		{"without a port", "ssh://git@phorge.example.com/source/r.git", "my-phorge", "ssh://git@my-phorge/source/r.git"},
		{"scp style", "git@phorge.example.com:source/r.git", "my-phorge", "git@my-phorge:source/r.git"},
		{"no hostname set", "ssh://git@phorge.example.com:2222/source/r.git", "", "ssh://git@phorge.example.com:2222/source/r.git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := replacePhorgeSSHHostname(tt.url, tt.hostname); got != tt.want {
				t.Errorf("Expected %q, got %q", tt.want, got)
			}
		})
	}

	t.Run("GHORG_SSH_HOSTNAME is applied to ssh clones only", func(t *testing.T) {
		repo := []phorgeTestRepo{{id: 1, name: "r", shortName: "r", uris: phorgeBuiltinURIs(1, "r", "r")}}

		setPhorgeTestEnv(t, "ssh")
		t.Setenv("GHORG_SSH_HOSTNAME", "my-phorge")
		_, client := newPhorgeTestServer(t, repo, nil)
		repos, err := client.GetOrgRepos("all-repos")
		if err != nil {
			t.Fatalf("GetOrgRepos failed: %v", err)
		}
		if want := "ssh://git@my-phorge:2222/source/r.git"; repos[0].CloneURL != want || repos[0].URL != want {
			t.Errorf("Expected clone url and url %q, got %q and %q", want, repos[0].CloneURL, repos[0].URL)
		}

		t.Setenv("GHORG_CLONE_PROTOCOL", "https")
		repos, err = client.GetOrgRepos("all-repos")
		if err != nil {
			t.Fatalf("GetOrgRepos failed: %v", err)
		}
		if want := "https://phorge.example.com/source/r.git"; repos[0].CloneURL != want {
			t.Errorf("Expected clone url %q, got %q", want, repos[0].CloneURL)
		}
	})
}

func TestPhorgeSCMData(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")
	t.Setenv("GHORG_INCLUDE_SCM_DATA", "true")
	t.Setenv("GHORG_REPO_FILTER_HOOK", "/path/to/hook")

	_, client := newPhorgeTestServer(t, []phorgeTestRepo{
		{id: 1, name: "GUNNAR Firmware", shortName: "gunnar-firmware", uris: phorgeBuiltinURIs(1, "gunnar-firmware", "gunnar-firmware")},
	}, nil)

	repos, err := client.GetOrgRepos("all-repos")
	if err != nil {
		t.Fatalf("GetOrgRepos failed: %v", err)
	}

	// Fields ghorg does not read have to be there too, a hook may filter on them
	var data struct {
		PHID   string `json:"phid"`
		Fields struct {
			Name   string `json:"name"`
			Policy struct {
				View string `json:"view"`
			} `json:"policy"`
		} `json:"fields"`
		Attachments struct {
			Projects struct {
				ProjectPHIDs []string `json:"projectPHIDs"`
			} `json:"projects"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(repos[0].SCMData, &data); err != nil {
		t.Fatalf("Could not parse scm data %q: %v", repos[0].SCMData, err)
	}
	if data.PHID == "" || data.Fields.Name != "GUNNAR Firmware" || data.Fields.Policy.View != "users" || data.Attachments.Projects.ProjectPHIDs == nil {
		t.Errorf("Expected the repo object as the api returned it, got %s", repos[0].SCMData)
	}
}

func TestPhorgeConduitErrors(t *testing.T) {
	setPhorgeTestEnv(t, "ssh")

	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{
			// Conduit reports its own errors with a 200
			name: "conduit error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"result":null,"error_code":"ERR-INVALID-AUTH","error_info":"API token \"bad\" has the wrong length."}`))
			},
			want: "ERR-INVALID-AUTH: API token \"bad\" has the wrong length.",
		},
		{
			name: "http error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "upstream is down", http.StatusBadGateway)
			},
			want: "unexpected response code 502",
		},
		{
			// For example the login page of something that is not phorge
			name: "not json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("<html><body>Log in</body></html>"))
			},
			want: "did not answer with json",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(tt.handler)
			defer server.Close()

			client := Phorge{Client: server.Client(), BaseURL: server.URL, Token: "api-testtoken"}
			_, err := client.GetOrgRepos("all-repos")
			if err == nil {
				t.Fatal("Expected an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Expected the error to contain %q, got: %v", tt.want, err)
			}
			if strings.Contains(err.Error(), client.Token) {
				t.Errorf("Expected no token in the error, got: %v", err)
			}
		})
	}

	t.Run("unreachable", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		client := Phorge{Client: server.Client(), BaseURL: server.URL, Token: "api-testtoken"}
		server.Close()

		_, err := client.GetOrgRepos("all-repos")
		if err == nil {
			t.Fatal("Expected an error")
		}
		if strings.Contains(err.Error(), client.Token) {
			t.Errorf("Expected no token in the error, got: %v", err)
		}
	})
}

func TestPhorgeNewClient(t *testing.T) {
	t.Run("base url is required", func(t *testing.T) {
		t.Setenv("GHORG_SCM_BASE_URL", "")
		t.Setenv("GHORG_PHORGE_TOKEN", "api-fromenv")
		_, err := Phorge{}.NewClient()
		if err == nil || !strings.Contains(err.Error(), "--base-url") {
			t.Errorf("Expected an error pointing to --base-url, got: %v", err)
		}
	})

	t.Run("token is required", func(t *testing.T) {
		t.Setenv("GHORG_SCM_BASE_URL", "https://phorge.example.com")
		t.Setenv("GHORG_PHORGE_TOKEN", "")
		_, err := Phorge{}.NewClient()
		if err == nil || !strings.Contains(err.Error(), "--no-token") {
			t.Errorf("Expected an error saying --no-token is not supported, got: %v", err)
		}
	})

	t.Run("http needs the insecure flag", func(t *testing.T) {
		t.Setenv("GHORG_SCM_BASE_URL", "http://phorge.example.com")
		t.Setenv("GHORG_PHORGE_TOKEN", "api-fromenv")
		t.Setenv("GHORG_INSECURE_PHORGE_CLIENT", "false")
		_, err := Phorge{}.NewClient()
		if err == nil || !strings.Contains(err.Error(), "--insecure-phorge-client") {
			t.Errorf("Expected an error pointing to --insecure-phorge-client, got: %v", err)
		}

		t.Setenv("GHORG_INSECURE_PHORGE_CLIENT", "true")
		if _, err := (Phorge{}).NewClient(); err != nil {
			t.Errorf("Expected http to be allowed with the insecure flag, got: %v", err)
		}
	})

	t.Run("token and base url are read from the environment", func(t *testing.T) {
		t.Setenv("GHORG_SCM_BASE_URL", "https://phorge.example.com/")
		t.Setenv("GHORG_PHORGE_TOKEN", "api-fromenv")
		t.Setenv("GHORG_INSECURE_PHORGE_CLIENT", "false")

		c, err := Phorge{}.NewClient()
		if err != nil {
			t.Fatalf("NewClient failed: %v", err)
		}
		client := c.(Phorge)
		// Without the trailing slash, method urls are built by appending to it
		if client.BaseURL != "https://phorge.example.com" {
			t.Errorf("Expected the base url without a trailing slash, got %q", client.BaseURL)
		}
		if client.Token != "api-fromenv" {
			t.Errorf("Expected the token from GHORG_PHORGE_TOKEN, got %q", client.Token)
		}
	})
}
