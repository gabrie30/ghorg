# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| 1.7.14+   | :white_check_mark: |

## Reporting a Vulnerability

For both major and minor vulnerabilities please raise a github issue on the repo.

Minor issues feel free to describe it in full detail, if it is a major vulnerability please note only that in the issue and we can work out a way to communicate privately.

## Verifying Releases

Release archives on the [releases page](https://github.com/gabrie30/ghorg/releases) are signed in CI by the [goreleaser workflow](.github/workflows/goreleaser.yml) using Sigstore keyless signing. No long-lived signing key exists. The signer is the workflow's GitHub identity, so a valid signature proves the archive was built by that workflow in this repository. You can verify an archive in either of the following ways.

### GitHub CLI

Each archive has a GitHub build provenance attestation (releases after v1.11.19). With the [GitHub CLI](https://cli.github.com/) installed, run:

```sh
gh attestation verify ghorg_<version>_<os>_<arch>.tar.gz \
  --repo gabrie30/ghorg \
  --signer-workflow gabrie30/ghorg/.github/workflows/goreleaser.yml
```

### Packslip

Each release has a signed manifest named `packslip.sigstore.json` (v1.11.17 and later) that lists every archive and its digest. Download it next to the archive, then with [packslip](https://packslip.dev/docs/install/) installed, run:

```sh
packslip verify packslip.sigstore.json \
  --identity-prefix https://github.com/gabrie30/ghorg/.github/workflows/goreleaser.yml@refs/tags/ \
  --artifact ghorg_<version>_<os>_<arch>.tar.gz
```

Check that the first line of output reads `ok: github.com/gabrie30/ghorg <version>` with the version you meant to download.

## Additional Links

- [Code scanning alerts](https://github.com/gabrie30/ghorg/security/code-scanning)
- [Dependabot alerts](https://github.com/gabrie30/ghorg/security/dependabot)
