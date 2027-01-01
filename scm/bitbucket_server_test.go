package scm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
)

// mockServerRepos serves n repos in pages. maxPage is the server-enforced page size (ignoring a larger requested
// limit) and gap is added to nextPageStart to simulate non-sequential offsets.
func mockServerRepos(t *testing.T, n, maxPage, gap int, authSeen *[]string) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*authSeen = append(*authSeen, r.Header.Get("Authorization"))
		mu.Unlock()

		start, _ := strconv.Atoi(r.URL.Query().Get("start"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 || limit > maxPage {
			limit = maxPage
		}
		// start is a logical index into the repos; gap makes the returned offsets non-sequential
		idx := start
		if gap > 0 {
			idx = start - (start/(maxPage+gap))*gap
		}
		end := min(idx+limit, n)

		values := []map[string]any{}
		for i := idx; i < end; i++ {
			values = append(values, map[string]any{
				"slug": fmt.Sprintf("repo%d", i), "name": fmt.Sprintf("repo%d", i), "id": i,
				"project": map[string]any{"key": "PROJ"},
				"links": map[string]any{"clone": []map[string]any{
					{"href": fmt.Sprintf("ssh://git@host:7999/proj/repo%d.git", i), "name": "ssh"},
				}},
			})
		}
		resp := map[string]any{"values": values, "size": len(values), "limit": limit, "start": start, "isLastPage": end >= n}
		if end < n {
			resp["nextPageStart"] = start + len(values) + gap
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func newServerClient(url string) Bitbucket {
	return Bitbucket{isServer: true, serverURL: url, httpClient: http.DefaultClient, username: "u", password: "p"}
}

func assertUniqueRepos(t *testing.T, repos []Repo, want int) {
	t.Helper()
	if len(repos) != want {
		t.Fatalf("expected %d repos, got %d", want, len(repos))
	}
	seen := map[string]bool{}
	for _, r := range repos {
		if seen[r.URL] {
			t.Errorf("duplicate repo %s", r.URL)
		}
		seen[r.URL] = true
	}
}

func TestServerPagination(t *testing.T) {
	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")

	cases := []struct {
		name         string
		n, page, gap int
	}{
		{"single page", 10, 1000, 0},
		{"server caps page at 25 (45 repos)", 45, 25, 0},
		{"exact page boundary", 50, 25, 0},
		{"small server page size", 45, 7, 0},
		{"empty project", 0, 25, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(tt *testing.T) {
			var auth []string
			srv := mockServerRepos(tt, tc.n, tc.page, tc.gap, &auth)
			defer srv.Close()
			c := newServerClient(srv.URL)

			repos, err := c.getServerProjectRepos("PROJ")
			if err != nil {
				tt.Fatal(err)
			}
			assertUniqueRepos(tt, repos, tc.n)

			repos, err = c.getServerUserRepos("u")
			if err != nil {
				tt.Fatal(err)
			}
			assertUniqueRepos(tt, repos, tc.n)
		})
	}
}

func TestServerSSHHostname(t *testing.T) {
	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")

	cases := []struct {
		name, hostname, wantCloneURL string
	}{
		{"not set", "", "ssh://git@host:7999/proj/repo0.git"},
		{"set", "my-bitbucket", "ssh://git@my-bitbucket:7999/proj/repo0.git"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(tt *testing.T) {
			tt.Setenv("GHORG_SSH_HOSTNAME", tc.hostname)
			var auth []string
			srv := mockServerRepos(tt, 1, 25, 0, &auth)
			defer srv.Close()

			repos, err := newServerClient(srv.URL).getServerProjectRepos("PROJ")
			if err != nil {
				tt.Fatal(err)
			}
			assertUniqueRepos(tt, repos, 1)
			if repos[0].CloneURL != tc.wantCloneURL {
				tt.Errorf("expected clone url %s, got %s", tc.wantCloneURL, repos[0].CloneURL)
			}
			// URL is set as the remote of the clone and keeps the real host, like the other SCMs
			if want := "ssh://git@host:7999/proj/repo0.git"; repos[0].URL != want {
				tt.Errorf("expected url %s, got %s", want, repos[0].URL)
			}
		})
	}
}

func TestServerPaginationNextPageStartIsFollowed(t *testing.T) {
	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")
	var starts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := r.URL.Query().Get("start")
		starts = append(starts, start)
		page := func(slug, next string, last bool) {
			body := fmt.Sprintf(`{"values":[{"slug":%q,"name":%q,"project":{"key":"P"},"links":{"clone":[{"href":"ssh://h/%s.git","name":"ssh"}]}}],"size":1,"isLastPage":%t%s}`,
				slug, slug, slug, last, next)
			_, _ = w.Write([]byte(body))
		}
		switch start {
		case "0":
			page("a", `,"nextPageStart":13`, false) // not start+size
		case "13":
			page("b", `,"nextPageStart":40`, false)
		default:
			page("c", "", true)
		}
	}))
	defer srv.Close()

	repos, err := newServerClient(srv.URL).getServerProjectRepos("P")
	if err != nil {
		t.Fatal(err)
	}
	assertUniqueRepos(t, repos, 3)
	if fmt.Sprint(starts) != "[0 13 40]" {
		t.Errorf("expected starts [0 13 40], got %v", starts)
	}
}

func TestServerPaginationRejectsBadNextPageStart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"values":[],"size":0,"isLastPage":false}`)) // no nextPageStart
	}))
	defer srv.Close()
	if _, err := newServerClient(srv.URL).getServerProjectRepos("P"); err == nil {
		t.Fatal("expected an error instead of an endless loop")
	}
}

func TestServerAuth(t *testing.T) {
	t.Setenv("GHORG_CLONE_PROTOCOL", "ssh")

	t.Run("basic", func(tt *testing.T) {
		var auth []string
		srv := mockServerRepos(tt, 3, 25, 0, &auth)
		defer srv.Close()
		if _, err := newServerClient(srv.URL).getServerProjectRepos("P"); err != nil {
			tt.Fatal(err)
		}
		if len(auth) == 0 || auth[0] != "Basic dTpw" { // base64("u:p")
			tt.Errorf("expected Basic auth, got %v", auth)
		}
	})

	t.Run("bearer takes precedence", func(tt *testing.T) {
		var auth []string
		srv := mockServerRepos(tt, 3, 25, 0, &auth)
		defer srv.Close()
		c := newServerClient(srv.URL)
		c.oauthToken = "secret-pat"
		if _, err := c.getServerProjectRepos("P"); err != nil {
			tt.Fatal(err)
		}
		if len(auth) == 0 || auth[0] != "Bearer secret-pat" {
			tt.Errorf("expected Bearer auth, got %v", auth)
		}
	})

	t.Run("NewClient reads the oauth token for server", func(tt *testing.T) {
		tt.Setenv("GHORG_SCM_BASE_URL", "https://bitbucket.example.com")
		tt.Setenv("GHORG_BITBUCKET_OAUTH_TOKEN", "tok")
		cl, err := Bitbucket{}.NewClient()
		if err != nil {
			tt.Fatal(err)
		}
		if b, ok := cl.(Bitbucket); !ok || !b.isServer || b.oauthToken != "tok" {
			tt.Errorf("unexpected client %+v", cl)
		}
	})
}

func TestServerErrorDoesNotLeakCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := newServerClient(srv.URL)
	c.oauthToken = "secret-pat"
	_, err := c.getServerProjectRepos("P")
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); containsAny(got, "secret-pat", "dTpw") {
		t.Errorf("error leaks credentials: %s", got)
	}
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		for i := 0; i+len(x) <= len(s); i++ {
			if s[i:i+len(x)] == x {
				return true
			}
		}
	}
	return false
}
