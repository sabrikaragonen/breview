# breview: one Go binary with an embedded React UI.

MODULE  := $(shell go list -m)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X $(MODULE)/internal/version.Version=$(VERSION) \
	-X $(MODULE)/internal/version.Commit=$(COMMIT) \
	-X $(MODULE)/internal/version.Date=$(DATE)

.PHONY: build web dev test test-go test-web test-install fmt lint snapshot notices release clean set-owner help

help:
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/\t/'

web: ## build the frontend into web/dist (embedded by the Go build)
	cd web && { [ -d node_modules ] || npm ci; } && npm run build

build: web ## build bin/breview with the UI embedded
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/breview .

# Two-terminal dev flow:
#   terminal 1:  make dev          (Go API on :7878, no browser)
#   terminal 2:  cd web && npm run dev   (Vite on :5173, proxies /api to :7878)
# The Go server serves whatever web/dist holds; open http://localhost:5173 for live reload.
dev: ## run the Go server for use with the Vite dev server
	go run . --no-open --port 7878 $(ARGS)

test: test-go test-web test-install ## run all tests and the TypeScript check

test-go:
	go test -race ./...

test-install:
	sh install_test.sh

test-web:
	cd web && { [ -d node_modules ] || npm ci; } && npm test && npx tsc --noEmit

fmt: ## format Go code with gofumpt
	gofumpt -l -w .

lint: ## go vet (+ gofumpt check)
	go vet ./...
	@test -z "$$(gofumpt -l .)" || { echo "gofumpt: unformatted files:"; gofumpt -l .; exit 1; }

snapshot: ## build every platform's archive into dist/ without publishing
	sh scripts/release.sh v0.0.0 --dry-run

notices: ## regenerate THIRD_PARTY_NOTICES.md from the frontend dependencies
	sh scripts/third-party-notices.sh

release: ## build and publish a GitHub release: make release VERSION=v0.1.0
	sh scripts/release.sh $(VERSION)

clean:
	rm -rf bin dist web/dist/*
	touch web/dist/.gitkeep

# Change the GitHub owner everywhere: make set-owner OWNER=acme
set-owner:
	@test -n "$(OWNER)" || { echo "usage: make set-owner OWNER=<github-owner>"; exit 1; }
	@grep -rIl 'sabrikaragonen/breview' --exclude-dir=node_modules --exclude-dir=.git --exclude-dir=bin --exclude-dir=dist . \
		| xargs perl -pi -e 's#sabrikaragonen/breview#$(OWNER)/breview#g'
	@echo "owner is now $(OWNER); run: go build ./... && make test-go"
