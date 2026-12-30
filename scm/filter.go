package scm

import (
	"net/url"
	"os"
	"regexp"
	"strings"
)

// SplitFilterList splits a comma-separated filter value, trimming spaces and
// dropping empty entries, so "go, rust" and a trailing comma work as expected.
// An empty entry would make a prefix filter match every repo name.
func SplitFilterList(value string) []string {
	var list []string
	for _, entry := range strings.Split(value, ",") {
		if entry = strings.TrimSpace(entry); entry != "" {
			list = append(list, entry)
		}
	}
	return list
}

func hasMatchingTopic(rpTopics []string) bool {
	envTopics := SplitFilterList(os.Getenv("GHORG_TOPICS"))

	// If user defined a list of topics, check if any match with this repo
	if len(envTopics) > 0 {
		for _, rpTopic := range rpTopics {
			for _, envTopic := range envTopics {
				if rpTopic == envTopic {
					return true
				}
			}
		}
		return false
	}

	// If no user defined topics are specified, accept any topics
	return true
}

// ReplaceSSHHostname replaces the hostname in an SSH clone URL with a custom hostname.
// This allows users to leverage SSH configs with multiple host aliases.
// For example: git@gitlab.com:org/repo.git -> git@my-gitlab-alias:org/repo.git
func ReplaceSSHHostname(sshURL string, newHostname string) string {
	if newHostname == "" {
		return sshURL
	}

	// Match SSH URLs in the ssh://[user@]hostname[:port]/path form, as
	// returned for example by Bitbucket Server, keeping user and port.
	if strings.HasPrefix(sshURL, "ssh://") {
		if u, err := url.Parse(sshURL); err == nil && u.Host != "" {
			if port := u.Port(); port != "" {
				u.Host = newHostname + ":" + port
			} else {
				u.Host = newHostname
			}
			return u.String()
		}
		return sshURL
	}

	// Match SSH URLs in the format git@hostname:path or git@hostname/path
	re := regexp.MustCompile(`^git@([^:/]+)([:\/])`)
	return re.ReplaceAllString(sshURL, "git@"+newHostname+"$2")
}
