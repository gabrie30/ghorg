# Azure DevOps Examples

> Note: all command line arguments can be permanently set in your `$HOME/.config/ghorg/conf.yaml` for more information see the [configuration](https://github.com/gabrie30/ghorg#configuration) section of the README.md.

To view all additional flags see the [sample-conf.yaml](https://github.com/gabrie30/ghorg/blob/master/sample-conf.yaml) or use `ghorg clone --help`. You can also read this page in your terminal with `ghorg examples azuredevops`.

## Quick Start

Clone every Git repository in an Azure DevOps organization, using a [personal access token](https://github.com/gabrie30/ghorg#azure-devops-setup) with Code (Read)

```
ghorg clone <org> --scm=azuredevops --token=XXXXXXX
```

Which will produce the following

```sh
$HOME/ghorg
└── org
    ├── repo1
    ├── repo2
    └── ...
```

## Things to know

1. Azure DevOps Services needs no `--base-url`; it defaults to `https://dev.azure.com`. For Azure DevOps Server, `--base-url` is the server root, for example `https://ado.example.com/tfs`, and the clone target is the collection: `ghorg clone DefaultCollection`. A server served over http also needs `--insecure-azuredevops-client`. The API version used is 7.0, which needs Azure DevOps Server 2022 or newer.

1. The `--token` flag also accepts a path to a file containing the token e.g. `--token=~/.config/ghorg/azuredevops-token.txt`.

1. An organization (or, on Server, a collection) is cloned with `--clone-type=org`, the default. One project is cloned with `--clone-type=user` and the target `org/project`, or `DefaultCollection/Project` on Server.

1. Repo names are only unique inside a project. Two projects that both have a repo named `docs` are cloned to `Platform_docs` and `Mobile_docs`. `--preserve-dir` keeps the project folders instead: `Platform/docs` and `Mobile/docs`.

1. Disabled repositories are left out, and `--prune` then removes a local clone of a repo once it is disabled. `--skip-archived` has no meaning here. `--skip-forks` leaves out repositories Azure DevOps marks as forks.

1. Running the same clone a second time will `git pull` and `git clean` every repo, overwriting local changes. If you work inside the clone directory use `--no-clean` or `--protect-local` (see [Don't miss these features](#dont-miss-these-features)).

## Examples

1. Clone an **organization**

    ```
    ghorg clone <org> --scm=azuredevops --token=XXXXXXX
    ```

1. Clone one **project**

    ```
    ghorg clone <org>/<project> --scm=azuredevops --clone-type=user --token=XXXXXXX
    ```

1. Clone an **organization** over SSH. The token is still used to list repositories; git uses your SSH key.

    ```
    ghorg clone <org> --scm=azuredevops --protocol=ssh --token=XXXXXXX
    ```

1. Clone from **Azure DevOps Server**. The base URL is the server root and the target is the collection.

    ```
    ghorg clone DefaultCollection --scm=azuredevops --base-url=https://ado.example.com/tfs --token=XXXXXXX
    ```

    One project on that server:

    ```
    ghorg clone DefaultCollection/Project --scm=azuredevops --clone-type=user --base-url=https://ado.example.com/tfs --token=XXXXXXX
    ```

## Don't Miss These Features

Cross provider flags that are easy to overlook — `--dry-run`, `--protect-local`, `--prune`, `--backup`, `--clone-depth=1`, `--stats-enabled`, ghorgignore/ghorgonly files, and more — are documented in one place in [examples/features.md](https://github.com/gabrie30/ghorg/blob/master/examples/features.md), or run `ghorg examples features`.
