package scm

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/gabrie30/ghorg/colorlog"
	gitlab "gitlab.com/gitlab-org/api/client-go"
)

var (
	perPage         = 100
	gitLabAllGroups = false
	gitLabAllUsers  = false
)

// compile-time assertion that Gitlab implements the Client interface
var _ Client = Gitlab{}

func init() {
	registerClient(Gitlab{})
}

type Gitlab struct {
	// extend the gitlab client
	*gitlab.Client
}

func (Gitlab) GetType() string {
	return "gitlab"
}

func (Gitlab) rootLevelSnippet(url string) bool {
	// A base url from conf.yaml or the environment ends with a slash
	baseURL := strings.TrimSuffix(os.Getenv("GHORG_SCM_BASE_URL"), "/")
	if baseURL != "" {
		customSnippetPattern := regexp.MustCompile(`^` + baseURL + `/-/snippets/\d+$`)
		return customSnippetPattern.MatchString(url)
	}
	// cloud instances
	// Check if the URL follows the pattern of a root level snippet
	rootLevelSnippetPattern := regexp.MustCompile(`^https://gitlab\.com/-/snippets/\d+$`)
	return rootLevelSnippetPattern.MatchString(url)
}

// GetOrgRepos fetches repo data from a specific group
func (c Gitlab) GetOrgRepos(targetOrg string) ([]Repo, error) {
	// id is what the API is called with, label is what messages show
	type groupTarget struct{ id, label string }
	allGroups := []groupTarget{}
	repoData := []Repo{}
	longFetch := false

	if targetOrg == "all-users" {
		colorlog.PrintErrorAndExit("When using the 'all-users' keyword the '--clone-type=user' flag should be set")
	}

	spinningSpinner.Start()
	defer spinningSpinner.Stop()

	if targetOrg == "all-groups" {
		gitLabAllGroups = true
		longFetch = true

		grps, err := c.GetTopLevelGroups()
		if err != nil {
			return nil, fmt.Errorf("error getting groups error: %v", err)
		}

		// Top level groups are fetched by numeric ID, see
		// https://github.com/gabrie30/ghorg/issues/399. The full path is only
		// kept so messages name the group.
		for _, g := range grps {
			id := strconv.FormatInt(g.ID, 10)
			allGroups = append(allGroups, groupTarget{id: id, label: fmt.Sprintf("%s (%s)", g.FullPath, id)})
		}

	} else {
		allGroups = append(allGroups, groupTarget{id: targetOrg, label: targetOrg})
	}

	// The group regexes are not applied to allGroups. They are applied in
	// filter(), which matches the full project path.
	for i, group := range allGroups {
		if longFetch {
			spinningSpinner.Stop()
			if i == 0 {
				fmt.Println("")
			}
			msg := fmt.Sprintf("fetching repos for group: %v", group.label)
			colorlog.PrintInfo(msg)
		}
		repos, err := c.GetGroupRepos(group.id)
		if err != nil {
			return nil, fmt.Errorf("error fetching repos for group '%s', error: %v", group.label, err)
		}

		repoData = append(repoData, repos...)

	}

	// A project shared with another group is returned both by the group that owns
	// it and by every group it is shared with. In all-groups mode that means the
	// same project is collected multiple times, which would clone it twice to the
	// same destination. Dedupe by clone URL so each project is only cloned once.
	repoData = dedupeReposByCloneURL(repoData)

	snippets, err := c.GetSnippets(repoData, targetOrg)
	if err != nil {
		spinningSpinner.Stop()
		colorlog.PrintError(fmt.Sprintf("Error getting snippets, error: %v", err))
	}
	repoData = append(repoData, snippets...)

	return repoData, nil
}

// dedupeReposByCloneURL returns repos with duplicate clone URLs removed,
// preserving the order of first occurrence. This guards against cloning the
// same project more than once when it is shared across multiple groups.
func dedupeReposByCloneURL(repos []Repo) []Repo {
	seen := make(map[string]struct{}, len(repos))
	deduped := make([]Repo, 0, len(repos))
	for _, r := range repos {
		if _, ok := seen[r.CloneURL]; ok {
			continue
		}
		seen[r.CloneURL] = struct{}{}
		deduped = append(deduped, r)
	}
	return deduped
}

// followNextPages fetches one page after another, starting at nextPage, until GitLab names no next page. GitLab
// leaves out the page count above 10,000 records, see https://docs.gitlab.com/api/rest/#pagination-response-headers
func followNextPages[T any](nextPage int64, fetch func(page int64) ([]T, *gitlab.Response, error)) ([]T, error) {
	var all []T
	for nextPage != 0 {
		items, resp, err := fetch(nextPage)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)

		// Guard against a malformed response that would loop forever
		if resp.NextPage != 0 && resp.NextPage <= nextPage {
			return nil, fmt.Errorf("gitlab returned an invalid next page after page %d", nextPage)
		}
		nextPage = resp.NextPage
	}
	return all, nil
}

// GetTopLevelGroups returns all top level groups, fetching pages in parallel
func (c Gitlab) GetTopLevelGroups() ([]*gitlab.Group, error) {
	opt := &gitlab.ListGroupsOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: int64(perPage),
			Page:    1,
		},
		TopLevelOnly: &[]bool{true}[0],
		AllAvailable: &[]bool{true}[0],
	}

	// Fetch first page to discover total number of pages
	groups, resp, err := c.Groups.ListGroups(opt)
	if err != nil {
		return nil, err
	}

	// If only one page, or no page count, there is nothing to fetch in parallel
	if resp.TotalPages <= 1 {
		rest, err := followNextPages(resp.NextPage, func(page int64) ([]*gitlab.Group, *gitlab.Response, error) {
			opt.Page = page
			return c.Groups.ListGroups(opt)
		})
		if err != nil {
			return nil, err
		}
		return append(groups, rest...), nil
	}

	// Multiple pages - fetch remaining pages in parallel
	return c.fetchTopLevelGroupsParallel(groups, int(resp.TotalPages))
}

// In this case take the cloneURL from the cloneTartet repo and just inject /snippets/:id before the .git
// cloud example
// http clone target url https://gitlab.com/ghorg-test-group/subgroup-2/foobar.git
// http snippet clone url https://gitlab.com/ghorg-test-group/subgroup-2/foobar/snippets/3711587.git
// ssh clone target url git@gitlab.com:ghorg-test-group/subgroup-2/foobar.git
// ssh snippet clone url git@gitlab.com:ghorg-test-group/subgroup-2/foobar/snippets/3711587.git
func (c Gitlab) createRepoSnippetCloneURL(cloneTargetURL string, snippetID string) string {
	// The clone target url already has the protocol, token and ssh hostname to use.
	// Only trim the trailing ".git", the host or the repo name can contain it too.
	return strings.TrimSuffix(cloneTargetURL, ".git") + "/snippets/" + snippetID + ".git"
}

// hosted example
// root snippet ssh clone url git@gitlab.example.com:snippets/1.git
// root snippet http clone url http://gitlab.example.com/snippets/1.git
func (c Gitlab) createRootLevelSnippetCloneURL(snippetWebURL string) string {
	// Web URL example, http://gitlab.example.com/-/snippets/1
	// Both http and ssh clone urls do not have the /-/ in them so just remove it first and add the .git extention
	cloneURL := strings.ReplaceAll(snippetWebURL, "/-/", "/") + ".git"
	if os.Getenv("GHORG_CLONE_PROTOCOL") == "https" {
		return c.addTokenToCloneURL(cloneURL, os.Getenv("GHORG_GITLAB_TOKEN"))
	}

	if os.Getenv("GHORG_INSECURE_GITLAB_CLIENT") == "true" {
		cloneURL = strings.Replace(cloneURL, "http://", "git@", 1)
	} else {
		cloneURL = strings.Replace(cloneURL, "https://", "git@", 1)
	}
	// git@gitlab.example.com/snippets/1.git
	cloneURL = strings.Replace(cloneURL, "/", ":", 1)
	// git@gitlab.example.com:snippets/1.git
	// Apply custom SSH hostname if configured
	return ReplaceSSHHostname(cloneURL, os.Getenv("GHORG_SSH_HOSTNAME"))
}

func (c Gitlab) getRepoSnippets(r Repo) []*gitlab.Snippet {
	var allSnippets []*gitlab.Snippet
	opt := &gitlab.ListProjectSnippetsOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: int64(perPage),
			Page:    1,
		},
	}

	for {
		snippets, resp, err := c.ProjectSnippets.ListSnippets(r.ID, opt)

		if resp != nil && resp.StatusCode == 403 {
			break
		}

		if err != nil {
			colorlog.PrintError(fmt.Sprintf("Error fetching snippets for project %s: %v, ignoring error and proceeding to next project", r.Name, err))
			break
		}

		allSnippets = append(allSnippets, snippets...)

		// Exit the loop when we've seen all pages.
		if resp.NextPage == 0 {
			break
		}

		// Update the page number to get the next page.
		opt.Page = resp.NextPage
	}

	return allSnippets
}

func (c Gitlab) getAllSnippets() []*gitlab.Snippet {
	var allSnippets []*gitlab.Snippet
	opt := &gitlab.ListAllSnippetsOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: int64(perPage),
			Page:    1,
		},
	}

	for {
		snippets, resp, err := c.Snippets.ListAllSnippets(opt)
		if err != nil {
			colorlog.PrintError(fmt.Sprintf("Issue fetching all snippets, not all snippets will be cloned error: %v", err))
			return allSnippets
		}

		allSnippets = append(allSnippets, snippets...)

		// Exit the loop when we've seen all pages.
		if resp.NextPage == 0 {
			break
		}

		// Update the page number to get the next page.
		opt.Page = resp.NextPage
	}

	return allSnippets
}

func (c Gitlab) GetSnippets(cloneData []Repo, target string) ([]Repo, error) {

	if os.Getenv("GHORG_CLONE_SNIPPETS") != "true" {
		return []Repo{}, nil
	}

	var allSnippetsToClone []*gitlab.Snippet

	// Snippets are converted into Repos so we can clone them
	snippetsToClone := []Repo{}

	// If it is a cloud group clone iterate over each project and try to get its snippets. We have to do this because if you use the /snippets/all endpoint it will return every public snippet from the cloud.
	if os.Getenv("GHORG_CLONE_TYPE") != "user" && os.Getenv("GHORG_SCM_BASE_URL") == "" {
		// Iterate over all projects in the group. If it has snippets add them
		colorlog.PrintInfo("Note: only snippets you have access to will be cloned. This process may take a while depending on the size of group you are trying to clone, please be patient.")
		for _, repo := range cloneData {
			snippets := c.getRepoSnippets(repo)
			allSnippetsToClone = append(allSnippetsToClone, snippets...)
		}
	} else {
		allSnippets := c.getAllSnippets()

		// if its an all-user or all-group clone, for each repo get its snippets then also include all root level snippets
		if target == "all-users" || target == "all-groups" {
			for _, repo := range cloneData {
				repoSnippets := c.getRepoSnippets(repo)
				allSnippetsToClone = append(allSnippetsToClone, repoSnippets...)
			}

			for _, snippet := range allSnippets {
				if c.rootLevelSnippet(snippet.WebURL) {
					allSnippetsToClone = append(allSnippetsToClone, snippet)
				}
			}
		} else if os.Getenv("GHORG_CLONE_TYPE") != "user" {
			// Handle single group clones on hosted instances
			for _, repo := range cloneData {
				repoSnippets := c.getRepoSnippets(repo)
				allSnippetsToClone = append(allSnippetsToClone, repoSnippets...)
			}
		}

	}

	for _, snippet := range allSnippetsToClone {
		snippetID := strconv.FormatInt(snippet.ID, 10)
		snippetTitle := ToSlug(snippet.Title)
		s := Repo{}
		s.IsGitLabSnippet = true
		s.CloneBranch = "main"
		s.GitLabSnippetInfo.Title = snippetTitle
		s.Name = snippetTitle
		s.GitLabSnippetInfo.ID = snippetID
		s.URL = snippet.WebURL
		s.SCMData = scmData(snippet)
		// If the snippet is not made on any repo its a root level snippet, this works for cloud
		if c.rootLevelSnippet(snippet.WebURL) {
			s.IsGitLabRootLevelSnippet = true
			s.CloneURL = c.createRootLevelSnippetCloneURL(snippet.WebURL)
			cloneData = append(cloneData, s)
		} else {
			// Since this isn't a root level repo we want to find which repo the snippet is coming from
			for _, cloneTarget := range cloneData {
				if cloneTarget.ID == strconv.FormatInt(snippet.ProjectID, 10) {
					// The project's name lets name filters keep or drop the snippet with it.
					// The snippet's own title stays in GitLabSnippetInfo.Title.
					s.Name = cloneTarget.Name
					s.CloneURL = c.createRepoSnippetCloneURL(cloneTarget.CloneURL, snippetID)
					s.Path = cloneTarget.Path
					// The snippets of an archived project follow it into _ghorg_archive
					s.IsArchived = cloneTarget.IsArchived
					s.GitLabSnippetInfo.URLOfRepo = cloneTarget.URL
					s.GitLabSnippetInfo.NameOfRepo = cloneTarget.Name
					cloneData = append(cloneData, s)
				}
			}
		}

		snippetsToClone = append(snippetsToClone, s)
	}

	return snippetsToClone, nil
}

// GetGroupRepos fetches repo data from a specific group with parallel pagination
func (c Gitlab) GetGroupRepos(targetGroup string) ([]Repo, error) {
	opt := &gitlab.ListGroupProjectsOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: int64(perPage),
			Page:    1,
		},
		IncludeSubGroups: gitlab.Ptr(true),
		WithShared:       gitlab.Ptr(os.Getenv("GHORG_GITLAB_INCLUDE_SHARED_PROJECTS") != "false"),
	}

	// Fetch first page to discover total number of pages
	ps, resp, err := c.Groups.ListGroupProjects(targetGroup, opt)
	if err != nil {
		if resp != nil && resp.StatusCode == 404 {
			return nil, fmt.Errorf("group '%s' does not exist", targetGroup)
		}
		return []Repo{}, err
	}

	// If only one page, return immediately
	if resp.TotalPages <= 1 && resp.NextPage == 0 {
		return c.filter(targetGroup, ps), nil
	}

	// More pages but no page count: GitLab leaves it out above 10,000 records, see
	// https://docs.gitlab.com/api/rest/#pagination-response-headers. List the projects again with keyset pagination
	if resp.TotalPages <= 1 {
		ps, err = c.listGroupProjectsKeyset(targetGroup, *opt)
		if err != nil {
			return nil, err
		}
		return c.filter(targetGroup, ps), nil
	}

	// Multiple pages - fetch remaining pages in parallel
	return c.fetchGroupReposParallel(targetGroup, ps, int(resp.TotalPages))
}

// listGroupProjectsKeyset lists all projects of a group with keyset pagination, ordered by id. Each page starts after
// the last id seen. With offset pages fetched one after another, a project deleted from a page already fetched moves
// every later project up one place, so one is skipped and --prune would delete its clone.
//
// GitLab.com honors keyset pagination here. Self-managed GitLab only does with the keyset_pagination_on_group_projects_api
// feature flag on, which is off by default since GitLab 19.7. Otherwise it sends offset page links, which are followed
// the same way, so all projects are still listed but without that protection
func (c Gitlab) listGroupProjectsKeyset(targetGroup string, opt gitlab.ListGroupProjectsOptions) ([]*gitlab.Project, error) {
	opt.Pagination = "keyset"
	opt.Page = 0
	opt.OrderBy = gitlab.Ptr("id")
	opt.Sort = gitlab.Ptr("asc")

	var all []*gitlab.Project
	var nextLink string
	for {
		var options []gitlab.RequestOptionFunc
		if nextLink != "" {
			options = append(options, gitlab.WithKeysetPaginationParameters(nextLink))
		}

		ps, resp, err := c.Groups.ListGroupProjects(targetGroup, &opt, options...)
		if err != nil {
			return nil, err
		}
		all = append(all, ps...)

		if resp.NextLink == "" {
			return all, nil
		}

		// Guard against a malformed response that would loop forever
		if resp.NextLink == nextLink {
			return nil, fmt.Errorf("gitlab returned the same next page link twice for group '%s'", targetGroup)
		}
		nextLink = resp.NextLink
	}
}

// GetUserRepos gets all of a users gitlab repos
func (c Gitlab) GetUserRepos(targetUsername string) ([]Repo, error) {
	cloneData := []Repo{}
	targetUsers := []string{}

	userOpts := &gitlab.ListUsersOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: int64(perPage),
			Page:    1,
		},
	}

	spinningSpinner.Start()
	defer spinningSpinner.Stop()

	if targetUsername == "all-users" {
		gitLabAllUsers = true
		for {
			allUsers, resp, err := c.Users.ListUsers(userOpts)
			if err != nil {
				return nil, fmt.Errorf("error getting all users, err: %v", err)
			}

			for _, u := range allUsers {
				targetUsers = append(targetUsers, u.Username)
			}

			if resp.NextPage == 0 {
				break
			}

			// Update the page number to get the next page.
			userOpts.Page = resp.NextPage
		}
	} else {
		targetUsers = append(targetUsers, targetUsername)
	}

	for _, targetUser := range targetUsers {
		projectOpts := &gitlab.ListProjectsOptions{
			ListOptions: gitlab.ListOptions{
				PerPage: int64(perPage),
				Page:    1,
			},
		}

		for {
			// Get the first page with projects.
			ps, resp, err := c.Projects.ListUserProjects(targetUser, projectOpts)
			if err != nil {
				// Do not go on with a partial list, --prune would delete the missing repos
				return nil, fmt.Errorf("error fetching repos for user '%s', error: %v", targetUser, err)
			}

			// filter from all the projects we've found so far.
			cloneData = append(cloneData, c.filter(targetUser, ps)...)

			// Exit the loop when we've seen all pages.
			if resp.NextPage == 0 {
				break
			}

			// Update the page number to get the next page.
			projectOpts.Page = resp.NextPage
		}
	}

	snippets, err := c.GetSnippets(cloneData, targetUsername)
	if err != nil {
		spinningSpinner.Stop()
		colorlog.PrintError(fmt.Sprintf("Error getting snippets, error: %v", err))
	}
	cloneData = append(cloneData, snippets...)
	return cloneData, nil
}

// NewClient create new gitlab scm client
func (Gitlab) NewClient() (Client, error) {
	baseURL := os.Getenv("GHORG_SCM_BASE_URL")
	token := os.Getenv("GHORG_GITLAB_TOKEN")

	var err error
	var c *gitlab.Client
	if baseURL != "" {
		if os.Getenv("GHORG_INSECURE_GITLAB_CLIENT") == "true" {
			defaultTransport := http.DefaultTransport.(*http.Transport)
			// Create new Transport that ignores self-signed SSL
			customTransport := &http.Transport{
				Proxy:                 defaultTransport.Proxy,
				DialContext:           defaultTransport.DialContext,
				MaxIdleConns:          defaultTransport.MaxIdleConns,
				IdleConnTimeout:       defaultTransport.IdleConnTimeout,
				ExpectContinueTimeout: defaultTransport.ExpectContinueTimeout,
				TLSHandshakeTimeout:   defaultTransport.TLSHandshakeTimeout,
				TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
			}
			client := &http.Client{Transport: customTransport}
			opt := gitlab.WithHTTPClient(client)
			c, err = gitlab.NewClient(token, gitlab.WithBaseURL(baseURL), opt)
			colorlog.PrintError("WARNING: USING AN INSECURE GITLAB CLIENT")
		} else {
			c, err = gitlab.NewClient(token, gitlab.WithBaseURL(baseURL))
		}

	} else {
		c, err = gitlab.NewClient(token)
	}
	return Gitlab{c}, err
}

func (Gitlab) addTokenToCloneURL(url string, token string) string {
	// allows for http and https for local testing
	splitURL := strings.Split(url, "://")
	return splitURL[0] + "://oauth2:" + token + "@" + splitURL[1]
}

func (c Gitlab) filter(group string, ps []*gitlab.Project) []Repo {
	var repoData []Repo

	isSubgroup := strings.Contains(group, "/")

	// Compile the group regexes once per page of projects. cmd validates them
	// before any API calls, so MustCompile only panics if that check is skipped.
	var groupMatchRe, groupExcludeRe *regexp.Regexp
	if regex := os.Getenv("GHORG_GITLAB_GROUP_MATCH_REGEX"); regex != "" {
		groupMatchRe = regexp.MustCompile(regex)
	}
	if regex := os.Getenv("GHORG_GITLAB_GROUP_EXCLUDE_MATCH_REGEX"); regex != "" {
		groupExcludeRe = regexp.MustCompile(regex)
	}

	for _, p := range ps {

		if os.Getenv("GHORG_SKIP_ARCHIVED") == "true" {
			if p.Archived {
				continue
			}
		}

		if os.Getenv("GHORG_SKIP_FORKS") == "true" {
			if p.ForkedFromProject != nil {
				continue
			}
		}

		if !hasMatchingTopic(p.Topics) {
			continue
		}

		// Apply GitLab group match regex to repository path (include only matching)
		if groupMatchRe != nil && !groupMatchRe.MatchString(p.PathWithNamespace) {
			continue
		}

		// Apply GitLab group exclude regex to repository path
		if groupExcludeRe != nil && groupExcludeRe.MatchString(p.PathWithNamespace) {
			continue
		}

		r := Repo{}

		r.Name = p.Name
		r.IsArchived = p.Archived
		r.ID = strconv.FormatInt(int64(p.ID), 10)

		// Blank the runner registration token on a copy so it is not handed to a hook that may log its input
		project := *p
		project.RunnersToken = ""
		r.SCMData = scmData(project)

		if os.Getenv("GHORG_BRANCH") == "" {
			defaultBranch := p.DefaultBranch
			if defaultBranch == "" {
				defaultBranch = "master"
			}
			r.CloneBranch = defaultBranch
		} else {
			r.CloneBranch = os.Getenv("GHORG_BRANCH")
		}

		path := p.PathWithNamespace

		// The PathWithNamespace includes the org/group name
		// https://github.com/gabrie30/ghorg/issues/228
		// https://github.com/gabrie30/ghorg/issues/267
		// https://github.com/gabrie30/ghorg/issues/271
		if !gitLabAllGroups && !gitLabAllUsers {
			if isSubgroup {
				if os.Getenv("GHORG_OUTPUT_DIR") == "" {
					path = strings.TrimPrefix(path, group)
				}
			} else {
				path = strings.TrimPrefix(path, group)
			}
		}

		r.Path = path
		r.ID = fmt.Sprint(p.ID)
		if os.Getenv("GHORG_CLONE_PROTOCOL") == "https" {
			r.CloneURL = c.addTokenToCloneURL(p.HTTPURLToRepo, os.Getenv("GHORG_GITLAB_TOKEN"))
			r.URL = p.HTTPURLToRepo
			repoData = append(repoData, r)
		} else {
			r.CloneURL = ReplaceSSHHostname(p.SSHURLToRepo, os.Getenv("GHORG_SSH_HOSTNAME"))
			r.URL = p.SSHURLToRepo
			repoData = append(repoData, r)
		}

		if p.WikiAccessLevel != gitlab.DisabledAccessControl && os.Getenv("GHORG_CLONE_WIKI") == "true" {
			wiki := Repo{}
			// The project's name lets name filters keep or drop the wiki with it, and renames
			// the wiki with the project when two projects share a name
			wiki.Name = p.Name
			wiki.IsWiki = true
			wiki.IsArchived = r.IsArchived
			wiki.CloneURL = wikiURL(r.CloneURL)
			wiki.URL = wikiURL(r.URL)
			wiki.CloneBranch = "master"
			wiki.Path = fmt.Sprintf("%s%s", path, ".wiki")
			wiki.SCMData = r.SCMData
			repoData = append(repoData, wiki)
		}
	}
	return repoData
}

// ToSlug converts a title into a URL-friendly slug.
func ToSlug(title string) string {
	// Convert to lowercase
	slug := strings.ToLower(title)

	// Replace spaces and special characters with hyphens
	slug = regexp.MustCompile(`[\s\p{P}]+`).ReplaceAllString(slug, "-")

	// Remove any non-alphanumeric characters except for hyphens
	slug = regexp.MustCompile(`[^a-z0-9-]+`).ReplaceAllString(slug, "")

	// Trim any leading or trailing hyphens
	slug = strings.Trim(slug, "-")

	return slug
}
