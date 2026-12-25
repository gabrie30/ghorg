#!/bin/bash

set -euo pipefail

echo "Running Codeberg Integration Tests"

cp ./ghorg /usr/local/bin

# Codeberg test org - a real Codeberg org containing test repos.
# For CI this is configured via repository secrets.
#
# Expected layout of the test org:
#   test         - private repo (validates token auth clone)
#   frontend-app - public repo, topic: ghorgtest
#   backend-app  - public repo, topic: ghorgtest
#   archived-app - public repo, archived (validates --skip-archived)
#   wiki-app     - public repo with wiki enabled and at least one wiki page
#   forked-app   - fork of another repo (validates --skip-forks)
CODEBERG_ORG=${CODEBERG_TEST_ORG:-"ghorg"}
TOTAL_REPOS=6

if [ -z "${CODEBERG_TOKEN:-}" ]; then
    echo "CODEBERG_TOKEN environment variable is not set"
    echo "Skipping codeberg integration tests"
    exit 0
fi

ghorg version

echo "Testing codeberg org: $CODEBERG_ORG"

# count_repos <dir> - count top level directories (cloned repos) in a clone target
count_repos() {
    find "$1" -mindepth 1 -maxdepth 1 -type d | wc -l | tr -d ' '
}

# Codeberg allows 40 git-upload-pack requests per IP in each 120 second window
# (response header RateLimit-Policy: "git_upload";q=40;w=120). Past that it
# answers HTTP 429, and ghorg pauses all git operations for 2 minutes and
# retries. Staying under the limit keeps CI runs predictable and avoids those
# pauses. A fresh clone makes 2 of these requests and a pull or fetch of an
# existing clone makes 1.
# The whole suite needs about 130, so it has to be spread over several windows.
# Override with CODEBERG_GIT_UPLOAD_QUOTA and CODEBERG_GIT_UPLOAD_WINDOW_SECONDS.
GIT_UPLOAD_QUOTA=${CODEBERG_GIT_UPLOAD_QUOTA:-36} # 40, less some headroom
GIT_UPLOAD_WINDOW_SECONDS=${CODEBERG_GIT_UPLOAD_WINDOW_SECONDS:-125} # 120, plus margin
CLONE_COST=2
PULL_COST=1
git_uploads_used=0

# reserve_git_uploads <requests> - call before each ghorg run with the number of
# git-upload-pack requests it will make. Waits for a fresh rate limit window
# first when the run would go over the quota of the current one.
reserve_git_uploads() {
    if [ $((git_uploads_used + $1)) -gt "$GIT_UPLOAD_QUOTA" ]; then
        echo "Waiting ${GIT_UPLOAD_WINDOW_SECONDS}s for the Codeberg git rate limit window to reset"
        sleep "$GIT_UPLOAD_WINDOW_SECONDS"
        git_uploads_used=0
    fi
    git_uploads_used=$((git_uploads_used + $1))
}

# Test 1: Clone an org with no config file (base URL defaults to codeberg.org)
reserve_git_uploads $((TOTAL_REPOS * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN

if [ -d "$HOME/ghorg/$CODEBERG_ORG" ] && [ "$(count_repos $HOME/ghorg/$CODEBERG_ORG)" -eq "$TOTAL_REPOS" ]
then
    echo "Pass: codeberg org clone using no configuration file ($TOTAL_REPOS repos)"
else
    echo "Fail: codeberg org clone using no configuration file, expected $TOTAL_REPOS repos got $(count_repos $HOME/ghorg/$CODEBERG_ORG 2>/dev/null || echo 0)"
    exit 1
fi

# Test 2: Private repo clone worked (token auth)
if [ -d "$HOME/ghorg/$CODEBERG_ORG/test" ]
then
    echo "Pass: codeberg private repo cloned with token auth"
else
    echo "Fail: codeberg private repo cloned with token auth"
    exit 1
fi

# Test 3: Clone with preserve-scm-hostname
reserve_git_uploads $((TOTAL_REPOS * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --preserve-scm-hostname

if [ -d "$HOME/ghorg/codeberg.org/$CODEBERG_ORG" ]
then
    echo "Pass: codeberg org clone preserving scm hostname"
else
    echo "Fail: codeberg org clone preserving scm hostname"
    exit 1
fi

# Test 4: Clone to a specific path with output-dir
reserve_git_uploads $((TOTAL_REPOS * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --path=/tmp --output-dir=testing_codeberg_output

if [ -d "/tmp/testing_codeberg_output" ]
then
    echo "Pass: codeberg org clone, custom path and output dir"
else
    echo "Fail: codeberg org clone, custom path and output dir"
    exit 1
fi

# Test 5: Clone with an explicit base-url pointing at codeberg.org
reserve_git_uploads $((TOTAL_REPOS * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --base-url=https://codeberg.org --path=/tmp --output-dir=testing_codeberg_baseurl

if [ -d "/tmp/testing_codeberg_baseurl" ]
then
    echo "Pass: codeberg org clone with explicit base-url"
else
    echo "Fail: codeberg org clone with explicit base-url"
    exit 1
fi

# Test 6: Clone with match-regex filter, only frontend-app should match
reserve_git_uploads $CLONE_COST
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --match-regex="^frontend" --path=/tmp --output-dir=testing_codeberg_regex

if [ -d "/tmp/testing_codeberg_regex/frontend-app" ] && [ "$(count_repos /tmp/testing_codeberg_regex)" -eq 1 ]
then
    echo "Pass: codeberg org clone with regex filter"
else
    echo "Fail: codeberg org clone with regex filter, expected only frontend-app"
    exit 1
fi

# Test 7: Skip archived repos, archived-app should be excluded
reserve_git_uploads $(((TOTAL_REPOS - 1) * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --skip-archived --path=/tmp --output-dir=testing_codeberg_skip_archived

if [ ! -d "/tmp/testing_codeberg_skip_archived/archived-app" ] && [ "$(count_repos /tmp/testing_codeberg_skip_archived)" -eq "$((TOTAL_REPOS - 1))" ]
then
    echo "Pass: codeberg org clone skipping archived repos"
else
    echo "Fail: codeberg org clone skipping archived repos, archived-app should be excluded"
    exit 1
fi

# Test 8: Skip forks, forked-app should be excluded
reserve_git_uploads $(((TOTAL_REPOS - 1) * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --skip-forks --path=/tmp --output-dir=testing_codeberg_skip_forks

if [ ! -d "/tmp/testing_codeberg_skip_forks/forked-app" ] && [ "$(count_repos /tmp/testing_codeberg_skip_forks)" -eq "$((TOTAL_REPOS - 1))" ]
then
    echo "Pass: codeberg org clone skipping forks"
else
    echo "Fail: codeberg org clone skipping forks, forked-app should be excluded"
    exit 1
fi

# Test 9: Filter by topic, only frontend-app and backend-app have topic ghorgtest
reserve_git_uploads $((2 * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --topics=ghorgtest --path=/tmp --output-dir=testing_codeberg_topics

if [ -d "/tmp/testing_codeberg_topics/frontend-app" ] && [ -d "/tmp/testing_codeberg_topics/backend-app" ] && [ "$(count_repos /tmp/testing_codeberg_topics)" -eq 2 ]
then
    echo "Pass: codeberg org clone filtering by topic"
else
    echo "Fail: codeberg org clone filtering by topic, expected only frontend-app and backend-app"
    exit 1
fi

# Test 10: Clone wikis, wiki-app has a wiki enabled
reserve_git_uploads $(((TOTAL_REPOS + 1) * CLONE_COST)) # repos plus the wiki-app wiki. Disabled wikis are refused before upload-pack.
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --clone-wiki --path=/tmp --output-dir=testing_codeberg_wiki

if [ -d "/tmp/testing_codeberg_wiki/wiki-app.wiki" ]
then
    echo "Pass: codeberg org clone with wikis"
else
    echo "Fail: codeberg org clone with wikis, expected wiki-app.wiki"
    exit 1
fi

# Test 10b: Re-clone with wikis, exercises the pull path of an existing wiki
# clone. Regression test for wikis on a main (not master) default branch.
reserve_git_uploads $(((TOTAL_REPOS + 1) * PULL_COST))
if GHORG_EXIT_CODE_ON_CLONE_INFOS=1 GHORG_EXIT_CODE_ON_CLONE_ISSUES=1 ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --clone-wiki --path=/tmp --output-dir=testing_codeberg_wiki
then
    echo "Pass: codeberg org re-clone with wikis (pull path)"
else
    echo "Fail: codeberg org re-clone with wikis (pull path)"
    exit 1
fi

# Test 11: Clone with configuration file in default location
mkdir -p $HOME/.config/ghorg
cp sample-conf.yaml $HOME/.config/ghorg/conf.yaml

sed "s/GHORG_OUTPUT_DIR:/GHORG_OUTPUT_DIR: testing_codeberg_conf/g" $HOME/.config/ghorg/conf.yaml > updated_conf.yaml && \
mv $HOME/.config/ghorg/conf.yaml $HOME/.config/ghorg/conf-bak.yaml && \
mv updated_conf.yaml $HOME/.config/ghorg/conf.yaml

reserve_git_uploads $((TOTAL_REPOS * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN

if [ -d "$HOME/ghorg/testing_codeberg_conf" ]
then
    echo "Pass: codeberg org clone, using config file in default location"
else
    echo "Fail: codeberg org clone, using config file in default location"
    exit 1
fi

# Restore original config
mv $HOME/.config/ghorg/conf-bak.yaml $HOME/.config/ghorg/conf.yaml

# Test 12: Clone with alternative config file path
reserve_git_uploads $((TOTAL_REPOS * CLONE_COST))
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --config=$PWD/scripts/testing_confs/alternative_clone_path_conf.yaml

if [ -d "/tmp/path_from_configuration_file" ]
then
    echo "Pass: codeberg org clone, alternative configuration file path"
else
    echo "Fail: codeberg org clone, alternative configuration file path"
    exit 1
fi

# Test 13: Prune test with preserve-scm-hostname
reserve_git_uploads $((TOTAL_REPOS * PULL_COST)) # prune untouched only fetches each existing repo, it never pulls or clones
ghorg clone $CODEBERG_ORG --scm=codeberg --token=$CODEBERG_TOKEN --preserve-scm-hostname --prune-untouched --prune-untouched-no-confirm

if [ -d "$HOME/ghorg/codeberg.org/$CODEBERG_ORG" ]
then
    echo "Pass: codeberg org clone with prune untouched"
else
    echo "Fail: codeberg org clone with prune untouched"
    exit 1
fi

echo ""
echo "=========================================="
echo "All codeberg integration tests passed!"
echo "=========================================="
