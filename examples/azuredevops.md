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

1. Azure DevOps Services needs no `--base-url`; it defaults to `https://dev.azure.com`. Azure DevOps Server needs `--base-url`, for example `https://azuredevops.example.com/collection`. A server served over http also needs `--insecure-azuredevops-client`.

1. The `--token` flag also accepts a path to a file containing the token e.g. `--token=~/.config/ghorg/azuredevops-token.txt`.

1. An organization is cloned with `--clone-type=org`, the default. One project is cloned with `--clone-type=user` and the target `org/project`.

1. Disabled repositories are left out. `--skip-archived` and `--skip-forks` have no meaning here: Azure DevOps does not report those on a Git repository.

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

1. Clone from **Azure DevOps Server**

    ```
    ghorg clone <org> --scm=azuredevops --base-url=https://azuredevops.example.com/collection --token=XXXXXXX
    ```

## Don't Miss These Features

Cross provider flags that are easy to overlook — `--dry-run`, `--protect-local`, `--prune`, `--backup`, `--clone-depth=1`, `--stats-enabled`, ghorgignore/ghorgonly files, and more — are documented in one place in [examples/features.md](https://github.com/gabrie30/ghorg/blob/master/examples/features.md), or run `ghorg examples features`.
