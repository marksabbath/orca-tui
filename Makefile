.PHONY: run test race cover lint vuln check gallery e2e e2e-real release-check snapshot

GO ?= go

# Tools run with `go run pkg@version`: pinned here, never added to go.mod.
STATICCHECK ?= honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK ?= golang.org/x/vuln/cmd/govulncheck@v1.11.0
GORELEASER  ?= github.com/goreleaser/goreleaser/v2@v2.20.7

run:
	$(GO) run ./cmd/orca-tui

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

# End-to-end: the real model against the fake runtime and CLI
# (internal/fakeorca), plus the cmd/orca-tui smoke test. Also part of race.
e2e:
	$(GO) test -race -count=1 ./internal/e2e/ ./cmd/orca-tui/

# Read-only checks against the real Orca, which must be running: socket and
# CLI reply shapes against what the TUI decodes and against the fake, and
# the agent mail grammar. Only listed reads are allowed; reports carry
# methods, field paths, kinds and counts, never content. Not part of
# test/check.
e2e-real:
	$(GO) test -tags e2ereal -count=1 -v -run TestRealOrcaReadOnly ./internal/e2ereal/

cover:
	$(GO) test -cover ./...

lint:
	test -z "$$(gofmt -l .)"
	$(GO) vet ./...
	$(GO) run $(STATICCHECK) ./...

vuln:
	$(GO) run $(GOVULNCHECK) ./...

# Everything to run before a commit.
check: lint race vuln

gallery:
	$(GO) run ./internal/theme/cmd/gallery

# Release config: validate it, and build every target into dist/ without
# publishing (the real release runs in .github/workflows/release.yml).
release-check:
	$(GO) run $(GORELEASER) check

snapshot:
	$(GO) run $(GORELEASER) release --snapshot --clean
