package git

import (
	"context"
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gabrie30/ghorg/scm"
)

// fastRateLimits makes rate limit pauses last milliseconds, sets the retry count, and gives the test a fresh shared
// gate that is reset again afterwards.
func fastRateLimits(t *testing.T, retries int) {
	t.Helper()
	t.Setenv("GHORG_RATE_LIMIT_WAIT_SECONDS", "5")
	t.Setenv("GHORG_RATE_LIMIT_RETRIES", strconv.Itoa(retries))
	unit := rateLimitWaitUnit
	rateLimitWaitUnit = time.Millisecond
	remoteGate = &rateLimitGate{}
	t.Cleanup(func() {
		rateLimitWaitUnit = unit
		remoteGate = &rateLimitGate{}
	})
}

func TestIsRateLimited(t *testing.T) {
	testCases := []struct {
		name   string
		stderr string
		want   bool
	}{
		{
			name:   "refused info/refs GET",
			stderr: "fatal: unable to access 'https://codeberg.org/ghorg/frontend-app.git/': The requested URL returned error: 429\n",
			want:   true,
		},
		{
			name:   "refused git-upload-pack POST",
			stderr: "error: RPC failed; HTTP 429 curl 22 The requested URL returned error: 429\nfatal: expected flush after ref listing\n",
			want:   true,
		},
		{
			name:   "authentication failed",
			stderr: "fatal: Authentication failed for 'https://codeberg.org/ghorg/test.git/'\n",
			want:   false,
		},
		{
			name:   "repository not found",
			stderr: "fatal: repository 'https://codeberg.org/ghorg/missing.git/' not found\n",
			want:   false,
		},
		{
			name:   "server error",
			stderr: "fatal: unable to access 'https://codeberg.org/ghorg/x.git/': The requested URL returned error: 500\n",
			want:   false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRateLimited(tc.stderr); got != tc.want {
				t.Errorf("isRateLimited(%q) = %v, want %v", tc.stderr, got, tc.want)
			}
		})
	}
}

func TestRateLimitGateTripsOnce(t *testing.T) {
	g := &rateLimitGate{}
	var started atomic.Int32
	var wg sync.WaitGroup
	for range 25 {
		wg.Go(func() {
			if g.trip(time.Minute) {
				started.Add(1)
			}
		})
	}
	wg.Wait()

	if got := started.Load(); got != 1 {
		t.Errorf("25 refused workers started %d pauses, want 1", got)
	}
}

func TestRateLimitGateWaitBlocksUntilPauseEnds(t *testing.T) {
	g := &rateLimitGate{}
	start := time.Now()
	g.trip(50 * time.Millisecond)

	g.wait()

	if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
		t.Errorf("wait returned after %v, want it to block until the 50ms pause ends", elapsed)
	}
}

func TestRateLimitErrorMessage(t *testing.T) {
	gitErr := errors.New("exit status 128")
	testCases := []struct {
		retries int
		want    string
	}{
		{retries: 5, want: "rate limited by codeberg.org (HTTP 429), gave up after 5 retries"},
		{retries: 0, want: "rate limited by codeberg.org (HTTP 429)"},
	}

	for _, tc := range testCases {
		err := &rateLimitError{host: "codeberg.org", retries: tc.retries, err: gitErr}
		if got := err.Error(); got != tc.want {
			t.Errorf("Error() = %q, want %q", got, tc.want)
		}
		if !errors.Is(err, gitErr) {
			t.Error("rateLimitError does not wrap git's error")
		}
	}
}

func TestRemoteHost(t *testing.T) {
	testCases := []struct {
		url  string
		want string
	}{
		{url: "https://codeberg.org/ghorg/test.git", want: "codeberg.org"},
		{url: "https://user@bitbucket.org/workspace/repo.git", want: "bitbucket.org"},
		{url: "https://user:pass@gitlab.example.com:8443/group/repo.git", want: "gitlab.example.com"},
		{url: "git@codeberg.org:ghorg/test.git", want: "the git host"},
		{url: "", want: "the git host"},
	}

	for _, tc := range testCases {
		if got := remoteHost(scm.Repo{URL: tc.url}); got != tc.want {
			t.Errorf("remoteHost(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}

	// CloneURL can hold credentials, so it is never read for messages
	if got := remoteHost(scm.Repo{CloneURL: "https://token@codeberg.org/ghorg/test.git"}); got != "the git host" {
		t.Errorf("Expected remoteHost to ignore CloneURL, got %q", got)
	}
}

func TestRunRemoteGitReturnsOtherFailuresUnchanged(t *testing.T) {
	isolateGit(t)
	fastRateLimits(t, 5)
	dir := t.TempDir() // not a git repository, so rev-parse fails with exit status 128
	runs := 0
	newCmd := func() *exec.Cmd {
		runs++
		return gitCommand(dir, "rev-parse", "--verify", "no-such-ref")()
	}

	err := runRemoteGit(scm.Repo{}, newCmd, nil)

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("runRemoteGit() = %v, want git's *exec.ExitError", err)
	}
	var rateLimited *rateLimitError
	if errors.As(err, &rateLimited) {
		t.Errorf("runRemoteGit() = %v, a failure without HTTP 429 must not be a rateLimitError", err)
	}
	if runs != 1 {
		t.Errorf("git ran %d times, want 1 (no retry without HTTP 429)", runs)
	}
}

// rateLimitServer serves bare repos over smart HTTP through git http-backend. It answers HTTP 429 to the next
// refuse requests, or to every request while refuse is negative.
type rateLimitServer struct {
	url      string       // URL of the served repo
	refuse   atomic.Int32 // requests left to refuse with 429, negative refuses all
	requests atomic.Int32 // requests received since the server was ready
}

// newRateLimitServer serves the bare repo at origin. It skips the test when git http-backend cannot serve it, for
// example on a git install without it.
func newRateLimitServer(t *testing.T, origin string) *rateLimitServer {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not found")
	}
	backend := &cgi.Handler{
		Path: gitPath,
		Args: []string{"http-backend"},
		Env:  []string{"GIT_PROJECT_ROOT=" + filepath.Dir(origin), "GIT_HTTP_EXPORT_ALL=1"},
	}

	s := &rateLimitServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		if n := s.refuse.Load(); n != 0 {
			if n > 0 {
				s.refuse.Add(-1)
			}
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL + "/" + filepath.Base(origin)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "git", "ls-remote", s.url).CombinedOutput(); err != nil {
		t.Skipf("git http-backend cannot serve test repos: %v\n%s", err, out)
	}
	s.requests.Store(0)
	return s
}

func TestCloneRetriesAfterRateLimit(t *testing.T) {
	origin, _ := newClonePair(t)
	fastRateLimits(t, 5)
	srv := newRateLimitServer(t, origin)
	// two refusals, so Clone's single generic retry alone cannot get through
	srv.refuse.Store(2)

	hostPath := filepath.Join(t.TempDir(), "clone")
	if err := NewGit().Clone(scm.Repo{CloneURL: srv.url, HostPath: hostPath}); err != nil {
		t.Fatalf("Clone() = %v, want success after two HTTP 429s", err)
	}
	if _, err := os.Stat(filepath.Join(hostPath, ".git")); err != nil {
		t.Errorf("clone has no .git directory: %v", err)
	}
}

func TestCloneGivesUpAfterRateLimitRetries(t *testing.T) {
	origin, _ := newClonePair(t)
	fastRateLimits(t, 2)
	srv := newRateLimitServer(t, origin)
	srv.refuse.Store(-1)

	err := NewGit().Clone(scm.Repo{CloneURL: srv.url, URL: srv.url, HostPath: filepath.Join(t.TempDir(), "clone")})

	var rateLimited *rateLimitError
	if !errors.As(err, &rateLimited) {
		t.Fatalf("Clone() = %v, want a rateLimitError", err)
	}
	if want := "rate limited by 127.0.0.1 (HTTP 429), gave up after 2 retries"; err.Error() != want {
		t.Errorf("Clone() error = %q, want %q", err.Error(), want)
	}
	// each refused attempt stops at its first request, and Clone must not add its generic retry on top
	if got := srv.requests.Load(); got != 3 {
		t.Errorf("server got %d requests, want 3 (one attempt and 2 retries)", got)
	}
}

func TestUpdatesRetryAfterRateLimit(t *testing.T) {
	updates := map[string]func(GitClient, scm.Repo) error{
		"Pull":             GitClient.Pull,
		"UpdateRemote":     GitClient.UpdateRemote,
		"FetchAll":         GitClient.FetchAll,
		"FetchCloneBranch": GitClient.FetchCloneBranch,
	}

	for name, update := range updates {
		t.Run(name, func(t *testing.T) {
			origin, work := newClonePair(t)
			fastRateLimits(t, 5)
			srv := newRateLimitServer(t, origin)
			mustGit(t, work, "remote", "set-url", "origin", srv.url)
			srv.refuse.Store(1)

			repo := scm.Repo{CloneURL: srv.url, HostPath: work, CloneBranch: "main"}
			if err := update(NewGit(), repo); err != nil {
				t.Fatalf("%s() = %v, want success after one HTTP 429", name, err)
			}
			if got := srv.requests.Load(); got < 2 {
				t.Errorf("server got %d requests, want the refused one and at least one after the retry", got)
			}
		})
	}
}
