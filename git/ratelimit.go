package git

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gabrie30/ghorg/colorlog"
	"github.com/gabrie30/ghorg/scm"
)

const (
	defaultRateLimitWaitSeconds = 120
	defaultRateLimitRetries     = 5
)

// rateLimitWaitUnit is the unit of GHORG_RATE_LIMIT_WAIT_SECONDS. Tests shrink it so pauses last milliseconds.
var rateLimitWaitUnit = time.Second

// remoteGate is shared by every git operation that talks to a remote, so one HTTP 429 pauses all of them.
var remoteGate = &rateLimitGate{}

// rateLimitGate pauses git network operations after a host answers HTTP 429. Codeberg, for example, allows 40
// git-upload-pack requests per IP every 120 seconds and refuses the rest until the window resets, so ghorg's
// parallel workers wait together instead of each sending requests that will be refused.
type rateLimitGate struct {
	mu          sync.Mutex
	pausedUntil time.Time
}

// wait blocks until the gate is open. It checks again after sleeping because another worker may have started a
// new pause in the meantime.
func (g *rateLimitGate) wait() {
	for {
		g.mu.Lock()
		d := time.Until(g.pausedUntil)
		g.mu.Unlock()
		if d <= 0 {
			return
		}
		time.Sleep(d)
	}
}

// trip closes the gate for wait unless it is already closed. It reports whether it started a new pause, so the
// caller prints one message however many workers were refused at once.
func (g *rateLimitGate) trip(wait time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if now.Before(g.pausedUntil) {
		return false
	}
	g.pausedUntil = now.Add(wait)
	return true
}

// isRateLimited reports whether git's stderr shows the host answered HTTP 429. The text comes from curl, which git
// does not translate, and appears whether the refused request was the GET of info/refs or a POST to git-upload-pack.
func isRateLimited(stderr string) bool {
	return strings.Contains(stderr, "returned error: 429")
}

// rateLimitError is returned when a host still answers HTTP 429 after every retry. It wraps git's error, so the exit
// code can still be read with errors.As.
type rateLimitError struct {
	host    string
	retries int
	err     error
}

func (e *rateLimitError) Error() string {
	if e.retries == 0 {
		return fmt.Sprintf("rate limited by %s (HTTP 429)", e.host)
	}
	return fmt.Sprintf("rate limited by %s (HTTP 429), gave up after %d retries", e.host, e.retries)
}

func (e *rateLimitError) Unwrap() error { return e.err }

// remoteHost returns the host of repo for messages. It reads URL, not CloneURL, because CloneURL can hold a token or
// password, and url.Hostname leaves out any username in URL.
func remoteHost(repo scm.Repo) string {
	u, err := url.Parse(repo.URL)
	if err != nil || u.Hostname() == "" {
		return "the git host"
	}
	return u.Hostname()
}

// envNonNegativeInt returns the integer in env var key, or fallback when it is unset, not a number, or negative.
func envNonNegativeInt(key string, fallback int) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

// gitCommand returns a function that builds `git args...` to run in dir, for runRemoteGit. An empty dir runs git in
// the current directory.
func gitCommand(dir string, args ...string) func() *exec.Cmd {
	return func() *exec.Cmd {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		return cmd
	}
}

// runRemoteGit runs a git command that talks to repo's remote, building a fresh command with newCmd for each attempt.
// When the host answers HTTP 429 it pauses every git network operation for GHORG_RATE_LIMIT_WAIT_SECONDS, calls
// beforeRetry if it is not nil, and tries again, up to GHORG_RATE_LIMIT_RETRIES times. Any other failure returns
// git's error unchanged. git's stderr is never returned because it can contain a clone URL with a token in it.
func runRemoteGit(repo scm.Repo, newCmd func() *exec.Cmd, beforeRetry func()) error {
	wait := time.Duration(envNonNegativeInt("GHORG_RATE_LIMIT_WAIT_SECONDS", defaultRateLimitWaitSeconds)) * rateLimitWaitUnit
	retries := envNonNegativeInt("GHORG_RATE_LIMIT_RETRIES", defaultRateLimitRetries)

	for attempt := 0; ; attempt++ {
		remoteGate.wait()

		cmd := newCmd()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil || !isRateLimited(stderr.String()) {
			return err
		}

		host := remoteHost(repo)
		if attempt == retries {
			return &rateLimitError{host: host, retries: retries, err: err}
		}
		if remoteGate.trip(wait) {
			colorlog.PrintInfo(fmt.Sprintf("Rate limited by %s (HTTP 429), pausing git operations for %v", host, wait))
		}
		if beforeRetry != nil {
			beforeRetry()
		}
	}
}
