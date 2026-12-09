# devmesh — lint, test, deploy the hub from code, backup and restore its state.
SHELL := /bin/bash
.SHELLFLAGS := -euo pipefail -c

SCRIPTS := $(shell find server client scripts docker install.sh -type f \( -name '*.sh' -o -path '*/sbin/*' -o -path '*/bin/*' \) 2>/dev/null | sort)
# Your own hub's settings (HOST, HUB_HOST, ACME_EMAIL, BACKUP_RECIPIENT, SSH) live in
# deploy.local.mk, which git ignores: copy deploy.local.mk.example. Command-line values win.
-include deploy.local.mk

REMOTE_SRC ?= /opt/devmesh-src
HOST ?=
HUB_HOST ?=
ACME_EMAIL ?=
BACKUP_RECIPIENT ?=
BACKUP ?=
AGE_IDENTITY ?= $(HOME)/.config/devmesh/backup.agekey
# ssh command used for rsync/ssh/scp, e.g. SSH="ssh -i ~/.ssh/id_ed25519"
SSH ?= ssh

# The web panel (ui/, Go). One binary per platform goes into the client bundle as
# client/libexec/dm-ui-<os>-<arch>; the installer of each device keeps the one that fits it.
UI_TARGETS ?= linux-amd64 linux-arm64 darwin-arm64 darwin-amd64 android-arm64
UI_VERSION := $(shell tr -d '[:space:]' <VERSION)
UI_BUILD := CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(UI_VERSION)"

.PHONY: help lint fmt test check integration integration-images hub restore backup-pull ui ui-check ui-dist ui-bundle

help:
	@echo "make check                         lint + unit tests (bats, stubs)"
	@echo "make integration                   real hub + machines in systemd containers (Docker)"
	@echo "make ui                            build the web panel for this machine (ui/bin/dm-ui; then: dm ui)"
	@echo "make ui-check                      gofmt + go vet + go test -race for the web panel"
	@echo "make ui-dist                       build the web panel for every platform into the client bundle"
	@echo "make hub HOST=root@ip HUB_HOST=hub.example.com [ACME_EMAIL=..] [BACKUP_RECIPIENT=age1..]"
	@echo "make restore HOST=root@ip BACKUP=file.tar.gz.age [AGE_IDENTITY=..]"
	@echo "make backup-pull                   fetch the latest encrypted backup via hub-admin"

lint:
	shellcheck -x $(SCRIPTS) tests/stubs/*
	shfmt -d -i 2 -ci $(SCRIPTS)

fmt:
	shfmt -w -i 2 -ci $(SCRIPTS)

test:
	PATH="/opt/homebrew/bin:/usr/local/bin:$$PATH" bats tests

check: lint test

ui:
	cd ui && $(UI_BUILD) -o bin/dm-ui ./cmd/dm-ui

ui-check:
	@cd ui && files=$$(gofmt -l .) && { test -z "$$files" || { echo "gofmt -w needed on: $$files"; exit 1; }; }
	cd ui && go vet ./... && go test -race -count=1 ./...

ui-dist:
	mkdir -p client/libexec
	find client/libexec -type f -name 'dm-ui-*' -delete
	cd ui && for t in $(UI_TARGETS); do \
		GOOS=$${t%-*} GOARCH=$${t#*-} $(UI_BUILD) -o ../client/libexec/dm-ui-$$t ./cmd/dm-ui; \
	done

# What "make hub" and "make restore" ship. With Go on this machine the panel is built now.
# Without Go, binaries already in client/libexec (built elsewhere with "make ui-dist" from the
# same commit) are shipped as they are; with neither, the bundle is the shell client alone and
# "dm ui" says the panel is not installed.
ui-bundle:
	@if command -v go >/dev/null 2>&1; then $(MAKE) --no-print-directory ui-dist; \
	elif ls client/libexec/dm-ui-* >/dev/null 2>&1; then \
		echo "go not found: shipping the web panel binaries already in client/libexec"; \
	else echo "go not found: the client bundle ships without the web panel (dm ui)"; fi

# Real end-to-end run in systemd containers (hub 20.04, machines 22.04/24.04). Needs Docker
# and internet (apt, GitHub releases). ~6 min. KEEP=1 leaves the containers for debugging.
integration-images:
	for b in 20.04 22.04 24.04; do docker build -q --build-arg BASE=ubuntu:$$b -t devmesh-it:$$b tests/integration >/dev/null; done

integration: integration-images
	PATH="/opt/homebrew/bin:/usr/local/bin:$$PATH" bash tests/integration/run.sh

# Build or re-apply the hub on a fresh or existing Debian/Ubuntu VPS (idempotent).
hub: ui-bundle
	@test -n "$(HOST)" || { echo "HOST=root@<ip> is required"; exit 2; }
	bash scripts/sign-dist.sh dist
	rsync -az --delete -e "$(SSH)" --exclude .git --exclude tests --exclude backups --exclude deploy.local.mk --exclude PLAN-OSS.md --exclude ui/bin ./ "$(HOST):$(REMOTE_SRC)/"
	$(SSH) "$(HOST)" "HUB_HOST='$(HUB_HOST)' ACME_EMAIL='$(ACME_EMAIL)' BACKUP_RECIPIENT='$(BACKUP_RECIPIENT)' bash $(REMOTE_SRC)/server/install-hub.sh"

# Decrypt locally (the hub never has the identity), push the state, rebuild the hub on it.
restore: ui-bundle
	@test -n "$(HOST)" -a -n "$(BACKUP)" || { echo "HOST and BACKUP are required"; exit 2; }
	bash scripts/sign-dist.sh dist; \
	umask 077; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	age -d -i "$(AGE_IDENTITY)" -o "$$tmp/state.tar.gz" "$(BACKUP)"; \
	rsync -az --delete -e "$(SSH)" --exclude .git --exclude tests --exclude backups --exclude deploy.local.mk --exclude PLAN-OSS.md --exclude ui/bin ./ "$(HOST):$(REMOTE_SRC)/"; \
	$(SSH) "$(HOST)" "cat > /root/devmesh-state.tar.gz" < "$$tmp/state.tar.gz"; \
	$(SSH) "$(HOST)" "HUB_HOST='$(HUB_HOST)' ACME_EMAIL='$(ACME_EMAIL)' BACKUP_RECIPIENT='$(BACKUP_RECIPIENT)' bash $(REMOTE_SRC)/server/install-hub.sh --restore /root/devmesh-state.tar.gz && shred -u /root/devmesh-state.tar.gz"

backup-pull:
	mkdir -p backups
	ssh hub-admin backup-latest > "backups/devmesh-$$(date -u +%Y%m%dT%H%M%SZ).tar.gz.age"
	@ls -1t backups | head -n 3
