.PHONY: help build install install-app flatpak-sources uninstall fmt lint lint-version-check gen gen-check test test-fork engine-it e2e mailtest-seed \
	verify check race ci vulncheck bump svu-version-check app-test app-build app-dev app-run mailtest-up mailtest-reset \
	tasks accept task task-verify task-finish clean changelog-advisory changelog-check test-changelog

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)

# govulncheck's release; the Go checksum database verifies the module.
GOVULNCHECK_VERSION := v1.9.0

# golangci-lint's release, read from mise.toml (frostyard/core ADR-0043).
GOLANGCI_LINT_VERSION := $(strip $(shell sed -n 's/^golangci-lint = "\(.*\)"/\1/p' mise.toml))
# svu's release, read from the same mise.toml pin; svu next names the version of
# the next candidate tag vX.Y.Z-rc.N.
SVU_VERSION := $(strip $(shell sed -n 's/^svu = "\(.*\)"/\1/p' mise.toml))
SVU ?= svu
# The Go release the project builds with: go.mod's toolchain line (its go line is
# only the minimum).
GO_VERSION := $(strip $(shell sed -n 's/^toolchain go\([0-9.]*\)$$/\1/p' go.mod))
# Tracked or new Go files outside third_party (the fork keeps upstream style)
# and outside docs/tasks (given files are checked when copied into place),
# skipping files deleted but not yet staged.
GO_FILES = $(shell git ls-files --cached --others --exclude-standard '*.go' | grep -v -e '^third_party/' -e '^docs/tasks/' | while read -r f; do [ -e "$$f" ] && echo "$$f"; done)

# The app toolchain runs in the nsl machine (docs/adr/0006-development-environment.md).
# CI, whose runner has the toolchain, runs the same targets with IN_NSL='sh -c'.
NSL_MACHINE ?= frostmail
IN_NSL := nsl run -m $(NSL_MACHINE) sh -lc
# The executor for task cards (ADR-0021): codex, with the user's Codex model
# unless EXECUTOR_MODEL names one; or opencode with EXECUTOR_MODEL as its
# provider/model (EXECUTOR=opencode EXECUTOR_MODEL=PROVIDER/MODEL).
EXECUTOR ?= codex
EXECUTOR_MODEL ?=

help: ## List targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | sed 's/:.*## /\t/' | expand -t 18

build: ## Build maild and mailctl into build/
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o build/ ./cmd/maild ./cmd/mailctl
	rm -rf build/cli-licenses
	python3 scripts/go-licences.py build/cli-licenses/go build/maild build/mailctl
	install -Dm644 LICENSE build/cli-licenses/LICENSE

PREFIX ?= $(HOME)/.local
UNIT_DIR ?= $(HOME)/.config/systemd/user

install: build ## Install maild and mailctl for this user and (re)start maild as a user service
	install -Dm755 build/maild $(PREFIX)/bin/maild
	install -Dm755 build/mailctl $(PREFIX)/bin/mailctl
	rm -rf $(PREFIX)/share/licenses/frostmail-cli
	mkdir -p $(PREFIX)/share/licenses/frostmail-cli
	cp -R build/cli-licenses/. $(PREFIX)/share/licenses/frostmail-cli/
	install -Dm644 packaging/systemd/maild.service $(UNIT_DIR)/maild.service
	systemctl --user daemon-reload
	systemctl --user enable maild.service
	systemctl --user restart maild.service

install-app: wails-build ## Package and install Frostmail Dev for this user (ADR-0089; the client is built in nsl)
	packaging/flatpak/install.sh

# The Flatpak's offline sources (docs/adr/0045-the-desktop-app-builds-as-a-flatpak-in-ci.md):
# the Go modules as flatpak-builder sources. Run it after any change to go.mod
# or go.sum; CI's Flatpak sources job fails on a stale file. Needs the network
# and Go.
flatpak-sources: ## Regenerate packaging/flatpak/go-sources.json (network, Go)
	scripts/flatpak-sources.sh

uninstall: ## Stop maild and remove it, mailctl and the user service; mail data stays
	-systemctl --user disable --now maild.service
	rm -f $(UNIT_DIR)/maild.service $(PREFIX)/bin/maild $(PREFIX)/bin/mailctl
	rm -rf $(PREFIX)/share/licenses/frostmail-cli
	systemctl --user daemon-reload

fmt: ## Format Go code
	gofmt -w $(GO_FILES)

gen: ## Regenerate the RPC contract from schema/rpc
	go run ./tools/rpcgen

gen-check: ## Fail if generated RPC files are stale
	go run ./tools/rpcgen -check

lint: lint-version-check ## Run the pinned golangci-lint, on Linux
	golangci-lint run

lint-version-check:
	@test -n "$(GOLANGCI_LINT_VERSION)" || { echo "mise.toml pins no golangci-lint"; exit 1; }
	@installed="$$(golangci-lint version --short 2>/dev/null)" || { \
		echo "golangci-lint $(GOLANGCI_LINT_VERSION) is required (install with: mise install)"; exit 1; }; \
	if [ "$$installed" != "$(GOLANGCI_LINT_VERSION)" ]; then \
		echo "expected golangci-lint $(GOLANGCI_LINT_VERSION), found $$installed (install with: mise install)"; exit 1; \
	fi

test: ## Run the engine's unit tests
	go test ./...

test-fork: ## Run the go-imap fork's tests
	cd third_party/go-imap && go test ./...

engine-it: ## Run integration tests against the mailtest container (reset first)
	dev/incus/mailtest.sh reset
	FROSTMAIL_IT_HOST=$$(dev/incus/mailtest.sh ip) go test -tags integration -count=1 ./...

# The gate triad (frostyard/core ADR-0043, ADR-0044). verify is credential-free
# and leaves a clean checkout clean; check formats first; ci adds the race
# detector and the app checks, which need the nsl machine.
verify: ## Tidy, generated files, vet, format, lint and unit tests
	go mod tidy -diff
	$(MAKE) --no-print-directory gen-check
	go vet ./...
	test -z "$$(gofmt -l $(GO_FILES))"
	$(MAKE) --no-print-directory lint
	go test ./...
	$(MAKE) --no-print-directory test-fork

check: fmt verify ## Format, then verify (the developer gate)

# The race gate: every package of `go list ./...` under the race detector.
# CI splits it over runners: RACE_SHARD=I/N runs shard I of N, and the N
# shards together hold every package once (tools/testshard). RACE_FLAGS adds
# go test flags; CI passes -count=1, so that no result comes from a cache.
RACE_SHARD ?=
RACE_FLAGS ?=
race: ## Run the tests under the race detector (RACE_SHARD=I/N: shard I of N)
ifeq ($(strip $(RACE_SHARD)),)
	go test -race $(RACE_FLAGS) ./...
else
	@set -e; all=$$(go list ./...); \
	pkgs=$$(printf '%s\n' "$$all" | go run ./tools/testshard -shard '$(RACE_SHARD)'); \
	echo "go test -race $(RACE_FLAGS)" $$pkgs; \
	go test -race $(RACE_FLAGS) $$pkgs
endif

# Advisory changelog-fragment findings; never fails the gate.
changelog-advisory:
	@if [ -n "$(BASE)" ] && [ -f .github/changelog.json ]; then \
		node scripts/changelog.mjs check --manifest .github/changelog.json --base "$(BASE)" --head HEAD --event local --advisory || echo "changelog: advisory check failed (non-gating)"; \
	else echo "changelog: no BASE or no manifest; advisory check skipped"; fi

changelog-check: ## Check fragments against BASE=<ref> (strict locally)
	@if [ -z "$(BASE)" ]; then echo "changelog-check requires BASE=<ref>"; exit 2; fi
	node scripts/changelog.mjs check --manifest .github/changelog.json --base "$(BASE)" --head HEAD --event local --strict

test-changelog: ## Run the changelog tool's fixtures
	node --test scripts/test-changelog.mjs

ci: verify wails-ui-check wails-build wails-test wails-live ## verify plus race tests and the app checks
	$(MAKE) --no-print-directory changelog-advisory
	$(MAKE) --no-print-directory test-changelog
	$(MAKE) --no-print-directory race

vulncheck: ## Report reachable vulnerabilities (govulncheck; needs the network)
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

zones: ## Regenerate internal/calendar/zones_gen.go from CLDR's pinned windowsZones.xml (network)
	go run ./tools/zonesgen

app-build: wails-build ## Build the app, the Wails client, into build/frostmail-wails (nsl)

svu-version-check:
	@test -n "$(SVU_VERSION)" || { echo "mise.toml pins no svu"; exit 1; }
	@command -v "$(SVU)" >/dev/null 2>&1 || { \
		echo "svu $(SVU_VERSION) is required for make bump (install with: mise install)"; exit 1; }
	@installed="$$($(SVU) --version 2>&1 | sed -n 's/^GitVersion:[[:space:]]*//p' | head -1)"; \
	if [ "$$installed" != "$(SVU_VERSION)" ]; then \
		echo "expected svu $(SVU_VERSION), found $${installed:-unknown} (install with: mise install)"; exit 1; \
	fi

# bump is the only sanctioned way to tag a release (core ADR-0012): the tag
# starts .github/workflows/release.yml. It tags the commit of a tested
# candidate, never a later commit of main. It runs
# `make verify` in the candidate's worktree, so the recipe calls `make`, not
# `$(MAKE)`: a recipe line that holds $(MAKE) is executed even under make -n,
# and this target pushes a tag. The temporary worktree is a new path, so mise
# would refuse its mise.toml (the candidate's own, from main) as untrusted:
# MISE_TRUSTED_CONFIG_PATHS trusts that path for the verify run only.
# Older candidates verify Flatpak exports relative to their checkout. Keep
# their worktree off temporary storage, which the Flatpak refuses for exports.
CANDIDATE ?=
bump: ## Tag the candidate's commit as the release and push the tag (CANDIDATE=vX.Y.Z-rc.N)
	@set -eu; \
	candidate='$(CANDIDATE)'; \
	printf '%s\n' "$$candidate" | grep -Eqx 'v[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+' || { \
		echo "make bump needs CANDIDATE=vX.Y.Z-rc.N, the candidate that passed the gate"; exit 1; }; \
	version=$${candidate%-rc.*}; \
	git fetch --tags origin main; \
	commit=$$(git rev-parse --verify "refs/tags/$$candidate^{commit}") || { \
		echo "the candidate tag $$candidate does not exist"; exit 1; }; \
	git merge-base --is-ancestor "$$commit" origin/main || { \
		echo "the candidate $$candidate is not on origin/main"; exit 1; }; \
	if git rev-parse -q --verify "refs/tags/$$version" >/dev/null; then \
		echo "the tag $$version already exists"; exit 1; \
	fi; \
	if git ls-remote --exit-code --tags origin "refs/tags/$$version" >/dev/null; then \
		echo "the tag $$version already exists on origin"; exit 1; \
	fi; \
	newest=$$(git tag --list 'v*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$$' | sort -V | tail -1); \
	if [ -n "$$newest" ]; then \
		if [ "$$version" = "$$newest" ] || [ "$$(printf '%s\n%s\n' "$$newest" "$$version" | sort -V | tail -1)" != "$$version" ]; then \
			echo "$$version is not newer than the newest release tag $$newest"; exit 1; \
		fi; \
	fi; \
	account_home=$$(getent passwd "$$(id -u)" | cut -d: -f6); \
	runtime=$${XDG_RUNTIME_DIR:-}; \
	case "$$runtime" in /*) runtime=$$(realpath -ms -- "$$runtime") ;; *) runtime= ;; esac; \
	dir=; \
	for base in "$${XDG_CACHE_HOME:-}" "$${HOME:+$$HOME/.cache}" "$${HOME:-}" \
			"$${account_home:+$$account_home/.cache}" "$$account_home"; do \
		case "$$base" in /*) ;; *) continue ;; esac; \
		base=$$(realpath -e -- "$$base" 2>/dev/null) || continue; \
		case "$$base" in /tmp|/tmp/*|/var/tmp|/var/tmp/*|*:*) continue ;; esac; \
		if [ -n "$$runtime" ]; then \
			case "$$base/" in "$${runtime%/}/"*) continue ;; esac; \
		fi; \
		fstype=$$(stat -f -c %T -- "$$base" 2>/dev/null) || continue; \
		case "$$fstype" in tmpfs|ramfs) continue ;; esac; \
		dir=$$(mktemp -d -- "$$base/frostmail-bump.XXXXXXXX" 2>/dev/null) && break; \
	done; \
	[ -n "$$dir" ] || { \
		echo "make bump needs a writable cache or home directory on persistent storage" >&2; exit 1; }; \
	trap '[ ! -d "$$dir" ] || rmdir -- "$$dir"' EXIT; \
	git worktree add --detach "$$dir" "$$commit" >/dev/null; \
	trap 'git worktree remove --force "$$dir"' EXIT; \
	MISE_TRUSTED_CONFIG_PATHS="$$dir$${MISE_TRUSTED_CONFIG_PATHS:+:$$MISE_TRUSTED_CONFIG_PATHS}" \
		make -C "$$dir" --no-print-directory verify; \
	test -z "$$(git -C "$$dir" status --porcelain)" || { \
		echo "make verify left the candidate's worktree unclean"; exit 1; }; \
	git worktree remove --force "$$dir"; \
	trap - EXIT; \
	git tag -a "$$version" "$$commit" -m "Version $$version (candidate $$candidate)"; \
	echo "Tagged $$version at $$commit (the candidate $$candidate); pushing it to origin..."; \
	git push origin "refs/tags/$$version"

app-test: ## Run the desktop app's shared Go tests
	go test ./internal/desktop/...

app-dev: build wails-build ## Run maild and the built app on fixture-free local state (nsl)
	$(IN_NSL) scripts/dev-app.sh

app-run: app-dev ## Alias for app-dev

mailtest-up: ## Create the incus test mail server
	dev/incus/mailtest.sh up

mailtest-reset: ## Restore the test mail server's clean snapshot
	dev/incus/mailtest.sh reset

mailtest-seed: ## Load mailgen mail for make e2e (test4: 5,000; test5: 50,000) as snapshot seeded
	dev/incus/mailtest.sh reset
	dev/incus/mailtest.sh seed test4 5000
	dev/incus/mailtest.sh seed test5 50000
	dev/incus/mailtest.sh snapshot seeded

e2e: ## Run the real binaries against the seeded mail server (needs make mailtest-seed)
	dev/incus/mailtest.sh reset seeded
	FROSTMAIL_E2E=1 FROSTMAIL_IT_HOST=$$(dev/incus/mailtest.sh ip) go test -tags integration -count=1 -timeout 30m -v ./tests/e2e/

tasks: ## List task cards
	@go run ./tools/taskrun list

accept: ## Run a task card's acceptance command: make accept T=0001
	@test -n "$(T)" || { echo "usage: make accept T=NNNN"; exit 2; }
	go run ./tools/taskrun accept $(T)

task: ## Run a task card through the executor (Codex by default): make task T=0001
	@test -n "$(T)" || { echo "usage: make task T=NNNN"; exit 2; }
	go run ./tools/taskrun -executor '$(EXECUTOR)' -model '$(EXECUTOR_MODEL)' run $(T)

task-verify: ## Check a task branch's scope, given files and gates
	go run ./tools/taskrun verify $(T)

task-finish: ## Verify, move the card to done/ and commit the task's work
	go run ./tools/taskrun finish $(T)

clean: ## Remove build output
	rm -rf build dist coverage.out coverage.html

# The Wails client (cmd/frostmail-wails; ADR-0066): a Go shell on Wails v3 and
# the React UI in cmd/frostmail-wails/frontend. It needs GTK 4 and WebKitGTK
# 6.0 with their headers, which the host lacks: its targets run in the nsl
# machine (dev/nsl/provision.sh), as the loader's do, and CI runs them with
# IN_NSL='sh -c'. The UI builds into frontend/dist, which the Go program
# embeds.
.PHONY: wails-ui wails-ui-check wails-ui-fmt wails-build wails-test wails-live wails-shot readme-pictures
WAILS := cmd/frostmail-wails
WAILS_UI = cd $(WAILS)/frontend && pnpm install --frozen-lockfile --silent
wails-ui: ## Build the Wails client's UI into cmd/frostmail-wails/frontend/dist (nsl)
	$(IN_NSL) '$(WAILS_UI) && pnpm exec vite build'

wails-ui-check: ## Lint (Biome), typecheck and test the Wails client's UI (nsl)
	$(IN_NSL) '$(WAILS_UI) && pnpm run check'

wails-ui-fmt: ## Format the Wails client's UI sources with Biome (nsl)
	$(IN_NSL) '$(WAILS_UI) && pnpm run fmt'

# FROSTMAIL_VERSION is the release's version, which the client's problem
# records carry (internal/problemrec); any other build is "dev".
#
# A program a person runs is built with Wails' production tag: without it
# Wails runs in its debug mode, with the engine's developer tools in every
# web view (plan 0022, Phase 3, row 16; internal/workflowcheck holds the
# tag). The live tests run the same build (scripts/wails-live.sh).
wails-build: wails-ui ## Build the Wails client into build/frostmail-wails (nsl: GTK 4, WebKitGTK 6.0)
	$(IN_NSL) 'cd $(WAILS) && go build -tags production -trimpath -ldflags "-s -w -X main.version=$${FROSTMAIL_VERSION:-dev}" -o ../../build/frostmail-wails .'
	$(IN_NSL) 'cd $(WAILS) && rm -rf ../../build/wails-licenses && python3 ../../scripts/go-licences.py ../../build/wails-licenses/go ../../build/frostmail-wails && cp -R frontend/dist/licenses/. ../../build/wails-licenses/ && install -Dm644 ../../LICENSE ../../build/wails-licenses/LICENSE'

wails-test: ## Vet and test the Wails client's Go shell (nsl)
	$(IN_NSL) 'cd $(WAILS) && go vet . && go vet -tags integration,production . && go test .'

# The live tests show the built UI, which the Go program embeds, so the UI
# is built first: the target works from a clean checkout.
wails-live: wails-ui ## Run the Wails client's tests with its live ones, in a real GTK 4 window under Xvfb (nsl)
	$(IN_NSL) 'scripts/wails-live.sh'

# Pictures of the client on made-up mail (tools/uifixture's showcase), into
# build/wails-shots. STEPS names a shell fragment of presses and pictures
# (scripts/wails-shot.sh); COMPOSITOR=1 draws shadows as a desktop does.
wails-shot: build wails-build ## Take pictures of the Wails client on made-up mail, under Xvfb (nsl)
	go build -o build/uifixture ./tools/uifixture
	$(IN_NSL) 'APP_BINARY=build/frostmail-wails COMPOSITOR=$(COMPOSITOR) scripts/wails-shot.sh build/wails-shots $(STEPS)'

# The README's pictures (docs/images), into build/readme-pictures: a run in
# GTK's dark theme for main.png, and a run in the light one for the others
# (scripts/readme-pictures.steps). A person looks at each picture before it
# replaces the one in docs/images (docs/design/testing.md, README screenshots).
README_SHOT := APP_BINARY=build/frostmail-wails COMPOSITOR=1 SIZE=1280x820 scripts/wails-shot.sh build/readme-pictures scripts/readme-pictures.steps
readme-pictures: build wails-build ## Take the README's pictures of the Wails client into build/readme-pictures (nsl)
	go build -o build/uifixture ./tools/uifixture
	rm -rf build/readme-pictures
	$(IN_NSL) 'DARK=1 $(README_SHOT)'
	$(IN_NSL) '$(README_SHOT)'
