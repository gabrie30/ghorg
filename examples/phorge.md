# Phorge Examples

> Note: all command line arguments can be permanently set in your `$HOME/.config/ghorg/conf.yaml` for more information see the [configuration](https://github.com/gabrie30/ghorg#configuration) section of the README.md.

To view all additional flags see the [sample-conf.yaml](https://github.com/gabrie30/ghorg/blob/master/sample-conf.yaml) or use `ghorg clone --help`. You can also read this page in your terminal with `ghorg examples phorge`.

## Quick Start

Clone every repo on a [Phorge](https://phorge.it) instance over SSH, using a [Conduit API token](https://we.phorge.it/book/phorge/article/conduit/)

```
ghorg clone all-repos --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh
```

Which will produce the following

```sh
$HOME/ghorg
└── your.phorge.instance.com
    ├── repo1
    ├── repo2
    └── ...
```

## Things to know

1. Phorge is the community fork of **Phabricator** and serves the same Conduit API, so `--scm=phorge` should work for Phabricator instances too. It has only been tested with Phorge.

1. Phorge is self hosted only, so `--base-url` is always required. Instances served over http additionally require `--insecure-phorge-client`.

1. **Phorge has no orgs and repos are not owned by users.** Repos are grouped by tagging them with **projects**, so what you clone is either
    - a project, by one of its hashtags: `ghorg clone <project_hashtag>`. The hashtag is shown on the project's page as `#hashtag`, give it without the `#` or quote it so your shell does not take it as a comment. Repos tagged with a subproject or milestone of the project are included, as they are when you search by project in Phorge.
    - everything the token can see: `ghorg clone all-repos`

    `--clone-type=user` is not supported.

1. Create a token in Phorge at Settings -> Conduit API Tokens -> Generate Token (`https://<your.phorge.instance.com>/settings/panel/apitokens/`). ghorg only calls the read only methods `project.search` and `diffusion.repository.search`, and sees the repos your account is allowed to see. Phorge requires a token for these also when the repos are public, so `--no-token` is not supported.

1. The `--token` flag also accepts a path to a file containing the token e.g. `--token=~/.config/ghorg/phorge-token.txt`.

1. **Use `--protocol=ssh` unless your instance serves repos over HTTP.** Many do not. ghorg defaults to https and tells you when no repo, or only some, can be cloned that way. With `--prune` it stops instead of leaving some out, since prune would remove their clones.

1. **The token is not used for cloning.** Phorge does not accept a Conduit token as a git password, so unlike with other providers ghorg does not put it in https clone URLs. Over SSH git uses the SSH key you added in Phorge. Over HTTPS git uses your Phorge username and [VCS password](https://we.phorge.it/book/phorge/article/diffusion_hosting/) (Settings -> VCS Password), which you should provide with a [git credential helper](https://git-scm.com/docs/gitcredentials).

1. ghorg clones from the URI Phorge shows as the repo's clone URI, with the SSH user and port your instance is configured with, e.g. `ssh://git@your.phorge.instance.com:2222/source/repo1.git`. `--ssh-hostname` replaces the hostname and keeps the port.

1. Repos are cloned into a folder named after their **short name**. A repo without a short name is named as Phorge names it in its clone URI, which is its name in lowercase with dashes, followed by its monogram: `My Repo` is cloned to `my-repo-R12`. The monogram is there since any number of repos can have the same name, and it is always there so that the folder of a repo never depends on which other repos exist. Give the repo a short name in Phorge (Manage Repository -> Basics) to get a folder without it.

1. These repos are always left out, since git cannot clone them
    - **inactive** repos, Phorge's take on archived. Phorge does not serve them, so they are left out with or without `--skip-archived`. As with `--skip-archived` on other providers, **`--prune` removes the clone of a repo once it is made inactive**. Leave out `--prune` if you want to keep those.
    - Mercurial and Subversion repos

1. A repo that was just created fails to clone until Phorge has set it up on its disk, which it does within a few seconds when its daemons run. It is listed under Issues until then.

1. An observed repo (one Phorge imports from another host) is cloned from Phorge, not from the host it observes.

1. `--topics`, `--skip-forks`, `--clone-wiki` and `--preserve-dir` have no meaning for Phorge. To select repos by anything Phorge knows about them use `--repo-filter-hook` with `--include-scm-data`, see [Filter with a hook](#filter-with-a-hook).

1. Running the same clone a second time will `git pull` and `git clean` every repo, overwriting local changes. If you work inside the clone directory use `--no-clean` or `--protect-local`.

1. The `--preserve-scm-hostname` flag will always create a top level folder in your GHORG_ABSOLUTE_PATH_TO_CLONE_TO with the hostname of the instance you are cloning from.

## Examples

1. Clone **every repo** on the instance. The folder is named after the instance's hostname.

    ```
    ghorg clone all-repos --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh
    ```

    Will produce the following

    ```sh
    $HOME/ghorg
    └── your.phorge.instance.com
        ├── repo1
        ├── repo2
        └── ...
    ```

1. Clone the repos tagged with a **project**, here the one with the hashtag `#backend`. The folder is named after the hashtag.

    ```
    ghorg clone backend --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh
    ```

    Will produce the following

    ```sh
    $HOME/ghorg
    └── backend
        ├── repo1
        └── repo2
    ```

1. Clone a project and keep it under a folder for the instance, useful when you clone from more than one

    ```
    ghorg clone backend --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh --preserve-scm-hostname
    ```

    Will produce the following

    ```sh
    $HOME/ghorg
    └── your.phorge.instance.com
        └── backend
            ├── repo1
            └── repo2
    ```

1. Clone every repo over **HTTPS**, for instances that serve repos that way. Git gets your username and VCS password from your credential helper.

    ```
    ghorg clone all-repos --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX
    ```

1. Clone all repos that are **prefixed** with "frontend" **into a folder** called "design_only"

    ```
    ghorg clone all-repos --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh --match-regex=^frontend --output-dir=design_only
    ```

1. Clone from an instance served over **http**, such as a local development instance

    ```
    ghorg clone all-repos --scm=phorge --base-url=http://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh --insecure-phorge-client
    ```

1. Clone through an entry in your `~/.ssh/config`, for example to pick an SSH key

    ```
    ghorg clone all-repos --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh --ssh-hostname=my-phorge-alias
    ```

1. See what would be cloned without cloning anything

    ```
    ghorg clone all-repos --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh --dry-run
    ```

## Filter with a hook

With `--include-scm-data` each repo passed to a `--repo-filter-hook` has a `scm_data` field holding the repo as [`diffusion.repository.search`](https://we.phorge.it/conduit/method/diffusion.repository.search/) returned it, with the `uris` and `projects` attachments. That makes every field Phorge has filterable: callsign, space, policies, description, tagged projects and more.

For example, to clone only the repos everyone logged in may see, save this as `visible-to-all-users.sh` and make it executable

```sh
#!/bin/sh
jq '[.[] | select(.scm_data.fields.policy.view == "users")]'
```

```
ghorg clone all-repos --scm=phorge --base-url=https://<your.phorge.instance.com> --token=api-XXXXXXX --protocol=ssh --include-scm-data --repo-filter-hook=./visible-to-all-users.sh
```

See [`--repo-filter-hook`](https://github.com/gabrie30/ghorg#--repo-filter-hook---custom-filtering-with-your-own-executable) in the README.md for how hooks work.
