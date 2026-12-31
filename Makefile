GOFILES := $(shell find . -name "*.go" -type f ! -path "./vendor/*" ! -path "*/bindata.go")
GOFMT ?= gofmt -s
GOLANGCI_LINT_VERSION ?= v2.12.2

.PHONY: install
install:
		mkdir -p ${HOME}/.config/ghorg
		cp sample-conf.yaml ${HOME}/.config/ghorg/conf.yaml

.PHONY: homebrew
homebrew:
		mkdir -p ${HOME}/.config/ghorg
		cp sample-conf.yaml ${HOME}/.config/ghorg/conf.yaml

.PHONY: fmt
fmt:
		$(GOFMT) -w $(GOFILES)

.PHONY: lint-install
lint-install:
		curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b $(shell go env GOPATH)/bin $(GOLANGCI_LINT_VERSION)

.PHONY: lint
lint:
		golangci-lint run ./...

# Saves the CHANGELOG.md entry as a draft release, then tags cmd/version.go's version and pushes it.
# See scripts/release.sh for details.
.PHONY: release
release:
		./scripts/release.sh


.PHONY: examples
examples:
		cp -rf examples/* cmd/examples-copy/
