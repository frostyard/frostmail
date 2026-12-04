.PHONY: help build build-windows install install-app flatpak-sources windows-installer windows-notifier uninstall fmt lint lint-version-check gen gen-check test test-fork engine-it e2e mailtest-seed \
	verify check race ci vulncheck web-build lodge-package deb deb-check bump svu-version-check app-test app-check-windows app-build app-dev app-run mailtest-up mailtest-reset \
	tasks accept task task-verify task-finish clean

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

build-windows: ## Cross-compile maild.exe (a GUI program: no console at sign-in) and mailctl.exe into build/windows/
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS) -H=windowsgui' -o build/windows/maild.exe ./cmd/maild
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o build/windows/mailctl.exe ./cmd/mailctl

# The Windows installer (plan 0022, Phase 4): scripts/windows-installer.sh
# builds the Wails client, maild and mailctl for Windows, and makensis
# compiles packaging/windows/frostmail.nsi on them, the notifier and the
# toast's icon. The client embeds its UI, so make wails-ui runs first.
# NOTIFIER is frostmail-notify.exe, which cargo builds in app/notify:
# make windows-notifier builds it in the nsl machine with MinGW's linker,
# where Windows CI built it with MSVC's.
# FROSTMAIL_VERSION=X.Y.Z is the installer's version, and
# FROSTMAIL_INSTALLER_CHECK=1 builds it under a check's names, into
# build/windows-installer-check. It runs where makensis is (the nsl
# machine has Debian's nsis), or on Windows, where the script downloads a
# pinned NSIS.
#
# No CI job runs these targets or uploads an installer (Brian's decision
# of 2026-12-01): plan 0018's candidate workflow is where one returns.
NOTIFIER ?= build/frostmail-notify.exe
windows-installer: wails-ui ## Build the Windows installer by hand (nsl; NOTIFIER=path to frostmail-notify.exe)
	$(IN_NSL) 'FROSTMAIL_VERSION="$(FROSTMAIL_VERSION)" FROSTMAIL_INSTALLER_CHECK="$(FROSTMAIL_INSTALLER_CHECK)" FROSTMAIL_BUILD_VERSION="$(VERSION)" FROSTMAIL_BUILD_COMMIT="$(COMMIT)" scripts/windows-installer.sh $(NOTIFIER)'

NOTIFY_WINDOWS := x86_64-pc-windows-gnu
windows-notifier: ## Build frostmail-notify.exe into build/ for the by-hand installer (nsl, MinGW's linker)
	$(IN_NSL) 'mkdir -p build && cd app/notify && CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER=x86_64-w64-mingw32-gcc cargo build --release --locked --target $(NOTIFY_WINDOWS) && cp "$$(cargo metadata --format-version 1 --no-deps --locked | python3 -c "import json,sys; print(json.load(sys.stdin)[\"target_directory\"])")/$(NOTIFY_WINDOWS)/release/frostmail-notify.exe" ../../build/frostmail-notify.exe'

PREFIX ?= $(HOME)/.local
UNIT_DIR ?= $(HOME)/.config/systemd/user

install: build ## Install maild and mailctl for this user and (re)start maild as a user service
	install -Dm755 build/maild $(PREFIX)/bin/maild
	install -Dm755 build/mailctl $(PREFIX)/bin/mailctl
	install -Dm644 packaging/systemd/maild.service $(UNIT_DIR)/maild.service
	systemctl --user daemon-reload
	systemctl --user enable maild.service
	systemctl --user restart maild.service

install-app: nsgo-build ## Package the app as a local Flatpak and install it for this user (ADR-0013)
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
	systemctl --user daemon-reload

fmt: ## Format Go code
	gofmt -w $(GO_FILES)

gen: ## Regenerate the RPC contract from schema/rpc
	go run ./tools/rpcgen

gen-check: ## Fail if generated RPC files are stale
	go run ./tools/rpcgen -check

lint: lint-version-check ## Run the pinned golangci-lint, on the Linux and the Windows build
	golangci-lint run
	GOOS=windows golangci-lint run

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
verify: ## Tidy, generated files, vet (Linux and Windows), format, lint and unit tests
	go mod tidy -diff
	$(MAKE) --no-print-directory gen-check
	go vet ./...
	GOOS=windows go vet ./...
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

ci: verify nsgo-test nsgo-build nsgo-build-windows wails-ui-check wails-build wails-build-windows wails-test wails-live ## verify plus race tests and the app checks
	$(MAKE) --no-print-directory race

vulncheck: ## Report reachable vulnerabilities (govulncheck; needs the network)
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

zones: ## Regenerate internal/calendar/zones_gen.go from CLDR's pinned windowsZones.xml (network)
	go run ./tools/zonesgen

app-build: nsgo-build ## Build the app binary into build/frostmail-nsgo

# web-build makes Lodge's mail app in build/web (docs/specs/lodge-app.md, The
# web build; ADR-0068): the Wails client's React UI, built by Vite in its
# mode "lodge" for the base /app/mail/, from the frozen lockfile, in the nsl
# machine. make deb packages it. It is the only web build: the NSGo client's
# and its loader are gone (plan 0021, Phase 3).
web-build: ## Build Lodge's mail app, the Wails client's UI in its Lodge mode, into build/web (nsl; docs/specs/lodge-app.md)
	rm -rf build/web
	$(IN_NSL) 'cd cmd/frostmail-wails/frontend && pnpm install --frozen-lockfile --silent && pnpm exec vite build --mode lodge --base /app/mail/ --outDir ../../../build/web --emptyOutDir'
	cp packaging/icons/icon.svg build/web/icon.svg

# lodge-package stages maild as lodge's mail app under LODGE_DESTDIR, in
# lodge's install layout (docs/specs/lodge-app.md), with
# packaging/lodge/stage.sh: the manifest with this build's version, the web
# build when make web-build has made one, maild and mailctl, the units and
# the sysusers.d entry. It replaces only mail's own files, so LODGE_DESTDIR
# may be a lodge root other apps share; it refuses an empty one, or /.
LODGE_DESTDIR ?= build/lodge-root
lodge-package: build ## Stage maild, its manifest, units and web build for lodge under LODGE_DESTDIR
	packaging/lodge/stage.sh "$(LODGE_DESTDIR)" "$(VERSION)" build

# deb packages the staged lodge app as dist/frostyard-maild_<DEB_VERSION>_amd64.deb
# with nFPM (frostyard/core ADR-0011, ADR-0058; packaging/nfpm.yaml). The
# binaries go in build/deb/bin, apart from build/, so a host build is never
# reused by accident, and the tree is staged from scratch into build/deb/root
# with packaging/lodge/stage.sh. A snapshot version starts with 0.0.0- (core
# ADR-0012); the release passes DEB_VERSION=X.Y.Z, the tag without its v.
DEB_VERSION ?= 0.0.0-$(COMMIT)-snapshot
DEB_FILE = dist/frostyard-maild_$(DEB_VERSION)_amd64.deb
DEB_LDFLAGS = -s -w -X main.version=$(DEB_VERSION) -X main.commit=$(COMMIT)
deb: ## Build dist/frostyard-maild_<DEB_VERSION>_amd64.deb with nFPM, after make web-build
	@test -f build/web/index.html || { echo "no web build in build/web: run make web-build first"; exit 1; }
	rm -rf build/deb
	mkdir -p build/deb/bin dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags '$(DEB_LDFLAGS)' -o build/deb/bin/ ./cmd/maild ./cmd/mailctl
	cp -R build/web build/deb/bin/web
	packaging/lodge/stage.sh build/deb/root "$(DEB_VERSION)" build/deb/bin
	chmod -R u=rwX,go=rX build/deb/root
	DEB_VERSION='$(DEB_VERSION)' nfpm package -p deb -f packaging/nfpm.yaml -t dist/
	$(MAKE) --no-print-directory deb-check DEB_VERSION='$(DEB_VERSION)'

# The web build is the React UI's (make web-build): its page, 1 stylesheet,
# its scripts and its fonts under assets/. The page must load them under
# /app/mail/, where Lodge serves the app: the desktop's build has the same
# file names, and its page names them at the root (--page). The NSGo client's web build that
# it replaced left nsgo.json beside the page and a Wasm program and NSGo's
# scripts in assets/; none may come back (ADR-0068).
DEB_WEB = /usr/share/lodge/apps/mail/web
deb-check: ## Check the .deb that make deb built (metadata, /usr only, root-owned, payload, key unit, the React web build)
	packaging/deb-check.py "$(DEB_FILE)" frostyard-maild "$(DEB_VERSION)" \
		--exec /usr/bin/maild --exec /usr/bin/mailctl --exec /usr/libexec/frostmail/make-secrets-key \
		--file /usr/lib/systemd/system/frostmail.socket --file /usr/lib/systemd/system/frostmail.service \
		--file /usr/lib/systemd/system/frostmail-secrets-key.service \
		--file /usr/lib/sysusers.d/frostmail.conf \
		--file $(DEB_WEB)/index.html --file $(DEB_WEB)/icon.svg \
		--page $(DEB_WEB)/index.html /app/mail/ \
		--glob '$(DEB_WEB)/assets/index-*.js' --glob '$(DEB_WEB)/assets/index-*.css' \
		--glob '$(DEB_WEB)/assets/*.woff2' \
		--absent '$(DEB_WEB)/nsgo.json' --absent '$(DEB_WEB)/*.wasm' \
		--absent '$(DEB_WEB)/assets/nsgo.*.js' --absent '$(DEB_WEB)/assets/wasm_exec.*.js' \
		--line /usr/lib/systemd/system/frostmail-secrets-key.service ConditionPathExists=!/etc/credstore.encrypted/frostmail-secrets-key \
		--line /usr/lib/systemd/system/frostmail-secrets-key.service Type=oneshot \
		--line /usr/lib/systemd/system/frostmail.service Requires=frostmail-secrets-key.service \
		--line /usr/lib/systemd/system/frostmail.service After=frostmail-secrets-key.service \
		--manifest /usr/share/lodge/apps/mail/app.json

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
# candidate (plan 0013, Phase 10), never a later commit of main, so the .deb
# and the Flatpak of a release hold the same code (Brian, T492a). It runs
# `make verify` in the candidate's worktree, so the recipe calls `make`, not
# `$(MAKE)`: a recipe line that holds $(MAKE) is executed even under make -n,
# and this target pushes a tag. The temporary worktree is a new path, so mise
# would refuse its mise.toml (the candidate's own, from main) as untrusted:
# MISE_TRUSTED_CONFIG_PATHS trusts that path for the verify run only.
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
	dir=$$(mktemp -d); \
	trap 'rm -rf "$$dir"; git worktree prune' EXIT; \
	git worktree add --detach "$$dir" "$$commit" >/dev/null; \
	MISE_TRUSTED_CONFIG_PATHS="$$dir$${MISE_TRUSTED_CONFIG_PATHS:+:$$MISE_TRUSTED_CONFIG_PATHS}" \
		make -C "$$dir" --no-print-directory verify; \
	test -z "$$(git -C "$$dir" status --porcelain)" || { \
		echo "make verify left the candidate's worktree unclean"; exit 1; }; \
	git tag -a "$$version" "$$commit" -m "Version $$version (candidate $$candidate)"; \
	echo "Tagged $$version at $$commit (the candidate $$candidate); pushing it to origin..."; \
	git push origin "refs/tags/$$version"

# The Go tests run on the host; the notifier's Rust tests run in the nsl
# machine (docs/adr/0006-development-environment.md), as app-check-windows
# does.
app-test: ## Run the desktop app's Go tests and the Windows notifier's Rust tests
	go test ./internal/desktop/...
	cd cmd/frostmail-nsgo && go test ./...
	$(IN_NSL) 'cd app/notify && cargo test --release'

# Windows CI builds the notifier (ADR-0038); here it is only type-checked.
app-check-windows: ## Type-check the notifier for Windows (nsl)
	$(IN_NSL) 'export CARGO_TARGET_DIR="$$CARGO_TARGET_DIR-windows" && cd app/notify && cargo check --release --target x86_64-pc-windows-msvc'

app-dev: build nsgo-build ## Run maild and the built app on fixture-free local state
	scripts/dev-app.sh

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
.PHONY: wails-ui wails-ui-check wails-ui-fmt wails-build wails-build-windows wails-syso wails-test wails-live wails-shot lodge-ui-app lodge-ui-smoke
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

# Windows' build needs no cgo: WebView2 is called from Go (ADR-0070). The
# live tests there run on a Windows desktop (scripts/wails-live.ps1).
WAILS_WINDOWS := GOOS=windows GOARCH=amd64 CGO_ENABLED=0
# The Windows program's icon is a compiled resource beside the client's
# sources, which go build links by its name (packaging/windows/frostmail.rc).
# Run this after a change of packaging/icons/icon.ico and commit the file:
# internal/workflowcheck fails while the 2 differ. windres is MinGW's.
wails-syso: ## Compile the Windows program's icon into cmd/frostmail-wails/frostmail_windows_amd64.syso (nsl, windres)
	$(IN_NSL) 'cd packaging/windows && x86_64-w64-mingw32-windres -O coff -o ../../$(WAILS)/frostmail_windows_amd64.syso frostmail.rc'

wails-build-windows: wails-ui ## Cross-compile the Wails client into build/windows/frostmail-wails.exe (a GUI program, no cgo)
	$(IN_NSL) 'cd $(WAILS) && $(WAILS_WINDOWS) go vet . && $(WAILS_WINDOWS) go vet -tags integration,production . && $(WAILS_WINDOWS) go build -tags production -trimpath -ldflags "-s -w -H windowsgui -X main.version=$${FROSTMAIL_VERSION:-dev}" -o ../../build/windows/frostmail-wails.exe .'

wails-test: ## Vet and test the Wails client's Go shell (nsl)
	$(IN_NSL) 'cd $(WAILS) && go vet . && go vet -tags integration,production . && go test .'

# The live tests show the built UI, which the Go program embeds, so the UI
# is built first: the target works from a clean checkout.
wails-live: wails-ui ## Run the Wails client's tests with its live ones, in a real GTK 4 window under Xvfb (nsl)
	$(IN_NSL) 'scripts/wails-live.sh'

# make web-build's output staged as Lodge's app directory, for
# dev/lodge/ui-smoke.py (plan 0021; ADR-0068). CI's job "App UI (make
# ui-check)", a required check, builds it, beside the snapshot .deb's.
LODGE_UI_STAGE := build/lodge-ui
lodge-ui-app: web-build ## Stage make web-build's output as Lodge's mail app in build/lodge-ui (nsl)
	rm -rf $(LODGE_UI_STAGE)
	mkdir -p $(LODGE_UI_STAGE)/apps/mail
	cp -R build/web $(LODGE_UI_STAGE)/apps/mail/web
	cp packaging/lodge/app.json $(LODGE_UI_STAGE)/apps/mail/

# The browser test of that build: a disposable Lodge, headless Firefox, the
# fixture mail. LODGE_TOOLS is a directory with lodge/{lodge-e2e,lodgectl,shell},
# geckodriver and firefox/firefox; no script of this repository makes it,
# so the test runs by hand, on the host. It follows attendance through a
# hidden tab, which takes minutes. With DEB=FILE it runs on what that .deb
# installs (make deb), maild included, in place of the staged build.
lodge-ui-smoke: ## Drive the web build in a disposable Lodge in headless Firefox (host; LODGE_TOOLS=DIR, DEB=FILE for a .deb)
	@test -n "$(LODGE_TOOLS)" || { echo "lodge-ui-smoke: set LODGE_TOOLS to the directory of Lodge's test tools" >&2; exit 2; }
	python3 dev/lodge/ui-smoke.py $(LODGE_TOOLS) $(if $(DEB),--deb $(DEB),--staged $(LODGE_UI_STAGE)/apps/mail) --attendance

# Pictures of the client on made-up mail (tools/uifixture's showcase), into
# build/wails-shots. STEPS names a shell fragment of presses and pictures
# (scripts/wails-shot.sh); COMPOSITOR=1 draws shadows as a desktop does.
wails-shot: build wails-build ## Take pictures of the Wails client on made-up mail, under Xvfb (nsl)
	go build -o build/uifixture ./tools/uifixture
	$(IN_NSL) 'APP_BINARY=build/frostmail-wails COMPOSITOR=$(COMPOSITOR) scripts/wails-shot.sh build/wails-shots $(STEPS)'

.PHONY: nsgo-build nsgo-build-windows nsgo-test nsgo-live nsgo-pictures webkit-check
nsgo-build: ## Build the desktop app, the NSGo client, into build/frostmail-nsgo
	scripts/build-nsgo-native.sh build/frostmail-nsgo

nsgo-build-windows: ## Cross-compile the NSGo client into build/windows/frostmail.exe (a GUI program)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 scripts/build-nsgo-native.sh build/windows/frostmail.exe

nsgo-test: ## Exercise the NSGo client's workflows headless on fixture mail
	cd cmd/frostmail-nsgo && go test -tags integration ./...

# The same suite in a real Linux window (plan 0016, rule 10). Xvfb gives it a
# screen of one size on every host and keeps its windows off the desktop.
# GDK_BACKEND=x11 is what keeps them off: without it GTK tries Wayland first,
# and with WAYLAND_DISPLAY unset it still finds a desktop's compositor at the
# default socket, wayland-0. NSGo's test command has no -tags flag, so the
# integration tag goes through GOFLAGS. GTK reads testdata/xdg's settings
# file last of the system's: it stops the text caret's blinking. Pictures go
# to cmd/frostmail-nsgo/.nsgo/test/screenshots/linux, which git ignores.
NSGO_LIVE = env -u WAYLAND_DISPLAY GDK_BACKEND=x11 XDG_SESSION_TYPE=x11 GOFLAGS=-tags=integration \
	XDG_CONFIG_DIRS=/etc/xdg:$(CURDIR)/cmd/frostmail-nsgo/testdata/xdg \
	xvfb-run -a -s "-screen 0 1600x1200x24" go tool nsgo test -target linux
nsgo-live: ## Run the shared client's workflows in a real Linux window, under Xvfb
	@command -v xvfb-run >/dev/null 2>&1 || { echo "make nsgo-live needs xvfb-run (the xvfb package)"; exit 1; }
	cd cmd/frostmail-nsgo && $(NSGO_LIVE) .

nsgo-pictures: webkit-check ## Take the kept pictures of the client's main views again (cmd/frostmail-nsgo/comparison/linux)
	@command -v xvfb-run >/dev/null 2>&1 || { echo "make nsgo-pictures needs xvfb-run (the xvfb package)"; exit 1; }
	cd cmd/frostmail-nsgo && $(NSGO_LIVE) -run '^TestPictures' -screenshots comparison/linux .

# A message's page is HTML in WebKitGTK 6.0. Without it the page shows
# "WebView is not available on Linux", and a picture of it is not the app's
# rendering, so a run without it cannot be the evidence a look change is
# committed from. CI installs libwebkitgtk-6.0-4; LD_LIBRARY_PATH is where a
# run from an extracted root finds it, the multiarch directories where an
# install does, and ld.so.cache knows a library installed elsewhere.
webkit-check:
	@for d in $$(printf '%s' "$$LD_LIBRARY_PATH" | tr ':' ' ') /usr/lib/x86_64-linux-gnu /usr/local/lib/x86_64-linux-gnu /lib/x86_64-linux-gnu; do \
		[ -e "$$d/libwebkitgtk-6.0.so.4" ] && exit 0; \
	done; \
	echo "make nsgo-pictures needs WebKitGTK 6.0 (libwebkitgtk-6.0-4): without it a message's page is a placeholder, not the app's rendering, and pictures taken then are not evidence"; \
	exit 1

