package scm

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/gabrie30/ghorg/colorlog"
)

// compile-time assertion that Phorge implements the Client interface
var _ Client = Phorge{}

func init() {
	registerClient(Phorge{})
}

// PhorgeAllReposTarget is the clone target that selects every repository on the instance instead of
// the ones tagged with a project.
const PhorgeAllReposTarget = "all-repos"

// phorgePageSize is the largest page Conduit serves, a bigger limit is rejected with ERR-INVALID-PAGE-SIZE
const phorgePageSize = 100

// Phorge is the client for Phorge (https://phorge.it). It should also work for Phabricator, which
// Phorge was forked from and which serves the same Conduit API, but is only tested with Phorge.
type Phorge struct {
	Client  *http.Client
	Token   string
	BaseURL string
}

func (Phorge) GetType() string {
	return "phorge"
}

// NewClient create new phorge scm client
func (Phorge) NewClient() (Client, error) {
	baseURL := strings.TrimRight(os.Getenv("GHORG_SCM_BASE_URL"), "/")
	if baseURL == "" {
		return nil, errors.New("phorge has no hosted cloud offering, set the url of your instance with GHORG_SCM_BASE_URL or the (--base-url) flag")
	}

	// Conduit's search methods require authentication, also on instances that allow public access,
	// so there is nothing GHORG_NO_TOKEN could list
	token := os.Getenv("GHORG_PHORGE_TOKEN")
	if token == "" {
		return nil, errors.New("phorge requires a token to list repos, also for public ones, so (--no-token) is not supported. Set GHORG_PHORGE_TOKEN or the (--token, -t) flag")
	}

	insecure := os.Getenv("GHORG_INSECURE_PHORGE_CLIENT") == "true"

	if strings.HasPrefix(baseURL, "http://") && !insecure {
		return nil, errors.New("you are attempting clone from an insecure phorge instance, you must set the (--insecure-phorge-client) flag to proceed")
	}

	hc := &http.Client{}
	if insecure {
		defaultTransport := http.DefaultTransport.(*http.Transport)
		// Create new Transport that ignores self-signed SSL
		hc.Transport = &http.Transport{
			Proxy:                 defaultTransport.Proxy,
			DialContext:           defaultTransport.DialContext,
			MaxIdleConns:          defaultTransport.MaxIdleConns,
			IdleConnTimeout:       defaultTransport.IdleConnTimeout,
			ExpectContinueTimeout: defaultTransport.ExpectContinueTimeout,
			TLSHandshakeTimeout:   defaultTransport.TLSHandshakeTimeout,
			TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
		}
		colorlog.PrintError("WARNING: USING AN INSECURE PHORGE CLIENT")
	}

	return Phorge{
		BaseURL: baseURL,
		Client:  hc,
		Token:   token,
	}, nil
}

// GetUserRepos always fails. A Phorge repository is not owned by a user, access to it is decided by
// its policies, so there is nothing a username could select.
func (Phorge) GetUserRepos(targetUsername string) ([]Repo, error) {
	return nil, fmt.Errorf("phorge repositories are not owned by users, so (--clone-type=user) is not supported. Clone the repos tagged with a project using 'ghorg clone <project-hashtag>' or every repo using 'ghorg clone %s'", PhorgeAllReposTarget)
}

// GetOrgRepos gets the repos tagged with a project, where targetOrg is one of the project's hashtags.
// Phorge has no orgs, projects are what it groups repos with. Repos tagged with a subproject or a
// milestone of the project are included, as they are when searching in Phorge itself. The target
// "all-repos" gets every repo the token can see.
func (c Phorge) GetOrgRepos(targetOrg string) ([]Repo, error) {
	spinningSpinner.Start()
	defer spinningSpinner.Stop()

	params := url.Values{}
	params.Set("attachments[uris]", "1")
	params.Set("attachments[projects]", "1")
	params.Set("limit", strconv.Itoa(phorgePageSize))

	if targetOrg != PhorgeAllReposTarget {
		projectPHID, err := c.projectPHID(targetOrg)
		if err != nil {
			return nil, err
		}
		params.Set("constraints[projects][0]", projectPHID)
	}

	var phorgeRepos []phorgeRepo
	for {
		var page struct {
			Data   []phorgeRepo `json:"data"`
			Cursor phorgeCursor `json:"cursor"`
		}
		if err := c.conduit("diffusion.repository.search", params, &page); err != nil {
			return nil, err
		}
		phorgeRepos = append(phorgeRepos, page.Data...)

		if page.Cursor.After == "" {
			break
		}
		params.Set("after", string(page.Cursor.After))
	}

	return c.filter(phorgeRepos)
}

// projectPHID looks up the PHID of the project with the given hashtag. Phorge compares hashtags
// case-insensitively, and a project answers to its primary hashtag and to its additional ones.
// The lookup is needed since searching repos by an unknown hashtag is not an error, it finds nothing.
func (c Phorge) projectPHID(hashtag string) (string, error) {
	hashtag = strings.TrimPrefix(hashtag, "#")

	params := url.Values{}
	params.Set("constraints[slugs][0]", hashtag)

	var result struct {
		Data []struct {
			PHID string `json:"phid"`
		} `json:"data"`
	}
	if err := c.conduit("project.search", params, &result); err != nil {
		return "", err
	}
	if len(result.Data) == 0 {
		return "", fmt.Errorf("no phorge project with the hashtag %q was found, or the token is not allowed to see it. Use the hashtag from the project's page (without the #), or 'ghorg clone %s' to clone every repo", hashtag, PhorgeAllReposTarget)
	}

	return result.Data[0].PHID, nil
}

// conduit calls a Conduit API method and decodes its result into result. Conduit takes form encoded
// parameters and reports its own errors in the body of a 200 response.
func (c Phorge) conduit(method string, params url.Values, result any) error {
	form := url.Values{}
	for key, values := range params {
		form[key] = values
	}
	form.Set("api.token", c.Token)

	rq, err := http.NewRequest("POST", c.BaseURL+"/api/"+method, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	rq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rq.Header.Set("Accept", "application/json")

	rs, err := c.Client.Do(rq)
	if err != nil {
		// The token is in the request body, not in the url, so the error is safe to show
		return fmt.Errorf("could not reach phorge: %w", err)
	}
	defer func() { _ = rs.Body.Close() }()

	body, err := io.ReadAll(rs.Body)
	if err != nil {
		return err
	}

	if rs.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected response code %d from phorge method %s: %q", rs.StatusCode, method, truncate(body, 200))
	}

	var response struct {
		Result    json.RawMessage `json:"result"`
		ErrorCode *string         `json:"error_code"`
		ErrorInfo *string         `json:"error_info"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return fmt.Errorf("phorge method %s did not answer with json, check that GHORG_SCM_BASE_URL (%s) is the url of a phorge instance: %q", method, c.BaseURL, truncate(body, 200))
	}
	if response.ErrorCode != nil {
		info := ""
		if response.ErrorInfo != nil {
			info = *response.ErrorInfo
		}
		return fmt.Errorf("phorge method %s failed with %s: %s", method, *response.ErrorCode, info)
	}

	return json.Unmarshal(response.Result, result)
}

func truncate(b []byte, max int) string {
	if len(b) > max {
		b = b[:max]
	}
	return string(b)
}

func (c Phorge) filter(phorgeRepos []phorgeRepo) ([]Repo, error) {
	protocol := os.Getenv("GHORG_CLONE_PROTOCOL")
	if protocol == "" {
		protocol = "https"
	}

	repos := []Repo{}
	// Repos left out because they have no clone URI for the protocol
	var noURI []string

	for _, pr := range phorgeRepos {
		// Phorge also hosts mercurial and subversion repos
		if pr.Fields.VCS != "git" {
			continue
		}

		// An inactive repo is what Phorge has for an archived one. Unlike an archived repo elsewhere it
		// cannot be cloned or pulled, Phorge does not serve it to users, so it is left out with or
		// without GHORG_SKIP_ARCHIVED.
		if pr.Fields.Status != "active" {
			continue
		}

		cloneURL, ok := phorgeCloneURI(pr.Attachments.URIs.URIs, protocol)
		if !ok {
			noURI = append(noURI, fmt.Sprintf("R%d %s", pr.ID, pr.Fields.Name))
			continue
		}

		r := Repo{}
		r.ID = strconv.FormatInt(pr.ID, 10)
		r.Name = phorgeRepoName(pr, cloneURL)
		r.Path = r.Name
		r.SCMData = pr.scmData

		if protocol == "ssh" {
			cloneURL = replacePhorgeSSHHostname(cloneURL, os.Getenv("GHORG_SSH_HOSTNAME"))
		}
		// The Conduit token is not added to https urls as other providers do. Phorge only accepts the
		// user's VCS password as a git password (authenticateHTTPRepositoryUser), which git asks for
		// or gets from a credential helper.
		r.CloneURL = cloneURL
		// ghorg sets the remote of the clone to URL, so it has to be the clone URI and not the web address
		r.URL = cloneURL

		if os.Getenv("GHORG_BRANCH") != "" {
			r.CloneBranch = os.Getenv("GHORG_BRANCH")
		} else if pr.Fields.DefaultBranch != "" {
			r.CloneBranch = pr.Fields.DefaultBranch
		} else {
			r.CloneBranch = "master"
		}

		repos = append(repos, r)
	}

	if len(noURI) > 0 {
		hint := "use (--protocol=ssh), or have phorge serve them over HTTP (diffusion.allow-http-auth)"
		if protocol == "ssh" {
			hint = "use (--protocol=https), or have phorge serve them over SSH"
		}
		if len(repos) == 0 {
			return nil, fmt.Errorf("none of the %d phorge repos can be cloned over %s, %s", len(noURI), protocol, hint)
		}
		// Prune removes the clones of repos that are not returned here. These repos still exist, and
		// may well have been cloned over the other protocol by an earlier run.
		if os.Getenv("GHORG_PRUNE") == "true" {
			return nil, fmt.Errorf("%d phorge repos cannot be cloned over %s (%s) and (--prune) would remove their clones, %s", len(noURI), protocol, strings.Join(noURI, ", "), hint)
		}
		colorlog.PrintInfo(fmt.Sprintf("Skipping %d phorge repos that cannot be cloned over %s (%s), %s", len(noURI), protocol, strings.Join(noURI, ", "), hint))
	}

	return repos, nil
}

// phorgeRepoName returns the name to clone a repo as, which is also the name of its folder.
//
// That is the repo's short name when it has one, Phorge keeps short names unique. A repo without one
// is named as Phorge names it in the clone URI, from its display name ("My Repo" becomes "my-repo").
// Any number of repos can share a display name, so the repo's monogram is appended: "my-repo-R12".
// It is always appended, not only when names clash in this run. Otherwise the folder of a repo would
// depend on which other repos the run happens to list, and creating, deactivating or filtering out a
// repo would move the clone of another one, which (--prune) then removes.
func phorgeRepoName(pr phorgeRepo, cloneURL string) string {
	if pr.Fields.ShortName != "" {
		return pr.Fields.ShortName
	}

	monogram := fmt.Sprintf("R%d", pr.ID)

	// Parsing fails for scp style uris (git@host:path), which the path functions handle as is
	uriPath := cloneURL
	if u, err := url.Parse(cloneURL); err == nil && u.Path != "" {
		uriPath = u.Path
	}
	// Phorge leaves the name out of the uri when the display name has no characters it can use
	if base := path.Base(uriPath); strings.HasSuffix(base, ".git") && base != ".git" {
		return strings.TrimSuffix(base, ".git") + "-" + monogram
	}

	return monogram
}

// phorgeCloneURI picks the URI to clone a repo from out of the URIs Phorge lists for it. It returns
// false when the repo has none for the protocol, for example when the instance does not serve HTTP.
//
// Only the URIs Phorge serves the repo on itself are candidates, as in Phorge's own getCloneURIs, so
// not the remote of an observed repo or a mirror it pushes to. Phorge serves each repo on up to three
// URIs per protocol, by short name, by callsign and by id. The one it shows as the clone URI in its web
// UI wins.
func phorgeCloneURI(uris []phorgeURI, protocol string) (string, bool) {
	var candidates []phorgeURI
	for _, u := range uris {
		if u.Fields.Disabled || u.Fields.Builtin.Identifier == "" {
			continue
		}
		if io := u.Fields.IO.Effective; io != "read" && io != "readwrite" {
			continue
		}
		if phorgeURIProtocol(u.Fields.URI.Effective) != protocol {
			continue
		}
		candidates = append(candidates, u)
	}

	if len(candidates) == 0 {
		return "", false
	}

	rank := func(u phorgeURI) int {
		if u.Fields.Display.Effective == "always" {
			return 0
		}
		switch u.Fields.Builtin.Identifier {
		case "shortname":
			return 1
		case "callsign":
			return 2
		}
		return 3
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return rank(candidates[i]) < rank(candidates[j])
	})

	return candidates[0].Fields.URI.Effective, true
}

// phorgeURIProtocol maps a clone URI to the GHORG_CLONE_PROTOCOL value it belongs to, or to "" when
// ghorg has no such protocol (git://, file://). http and https are both the https protocol.
func phorgeURIProtocol(uri string) string {
	scheme, _, hasScheme := strings.Cut(uri, "://")
	if !hasScheme {
		// scp style, git@host:path
		if strings.Contains(uri, "@") && strings.Contains(uri, ":") {
			return "ssh"
		}
		return ""
	}

	switch strings.ToLower(scheme) {
	case "ssh":
		return "ssh"
	case "http", "https":
		return "https"
	}
	return ""
}

// replacePhorgeSSHHostname replaces the hostname of an ssh clone URI and keeps its port. Phorge writes
// them as ssh://git@host:2222/source/repo.git, a form ReplaceSSHHostname does not match.
func replacePhorgeSSHHostname(sshURL string, newHostname string) string {
	if newHostname == "" {
		return sshURL
	}

	u, err := url.Parse(sshURL)
	if err != nil || u.Scheme != "ssh" {
		return ReplaceSSHHostname(sshURL, newHostname)
	}

	if port := u.Port(); port != "" {
		u.Host = newHostname + ":" + port
	} else {
		u.Host = newHostname
	}
	return u.String()
}

// phorgeCursor is the paging cursor of a Conduit search method. After is the position to pass to get
// the next page, it is null on the last one.
type phorgeCursor struct {
	After phorgeCursorPosition `json:"after"`
}

// phorgeCursorPosition is a cursor position, which Conduit sends as a string, a number or null
type phorgeCursorPosition string

func (p *phorgeCursorPosition) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "null" {
		*p = ""
		return nil
	}
	*p = phorgeCursorPosition(strings.Trim(raw, `"`))
	return nil
}

// phorgeRepo is a repository as returned by diffusion.repository.search
type phorgeRepo struct {
	ID     int64  `json:"id"`
	PHID   string `json:"phid"`
	Fields struct {
		Name          string `json:"name"`
		VCS           string `json:"vcs"`
		ShortName     string `json:"shortName"`
		Status        string `json:"status"`
		DefaultBranch string `json:"defaultBranch"`
	} `json:"fields"`
	Attachments struct {
		URIs struct {
			URIs []phorgeURI `json:"uris"`
		} `json:"uris"`
	} `json:"attachments"`
	// scmData is the repo object as returned by the API, see UnmarshalJSON
	scmData json.RawMessage
}

// UnmarshalJSON keeps the repo object for Repo.SCMData exactly as returned by the API. Marshaling the
// struct instead would drop the fields ghorg does not read, which a filter hook may want.
func (r *phorgeRepo) UnmarshalJSON(data []byte) error {
	type plainPhorgeRepo phorgeRepo
	if err := json.Unmarshal(data, (*plainPhorgeRepo)(r)); err != nil {
		return err
	}
	// scmData returns a copy, which is required since the decoder may reuse data after this returns
	r.scmData = scmData(json.RawMessage(data))
	return nil
}

// phorgeURI is one of the URIs of a repository, from the uris attachment
type phorgeURI struct {
	Fields struct {
		URI struct {
			Effective string `json:"effective"`
		} `json:"uri"`
		// IO is what Phorge does with the URI: read and readwrite are served by Phorge, observe is a
		// remote it fetches from, mirror one it pushes to
		IO struct {
			Effective string `json:"effective"`
		} `json:"io"`
		// Display is "always" for the URIs shown in the web UI
		Display struct {
			Effective string `json:"effective"`
		} `json:"display"`
		Disabled bool `json:"disabled"`
		// Builtin is set for the URIs Phorge serves itself
		Builtin struct {
			Identifier string `json:"identifier"`
		} `json:"builtin"`
	} `json:"fields"`
}
