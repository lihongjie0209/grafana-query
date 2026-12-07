.DEFAULT_GOAL := help

GO ?= go
PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
CODEX_HOME ?= $(HOME)/.codex
SKILLDIR ?= $(CODEX_HOME)/skills
BUILD_DIR ?= build

.PHONY: help build test install install-bin install-skill
help:
	@printf '%s\n' 'make install       Install gq and the Grafana Query skill locally' 'make build         Build build/gq' 'make test          Run Go tests and vet' 'make install-bin   Install only gq' 'make install-skill Install only the skill' 'Override BINDIR, SKILLDIR, CODEX_HOME, PREFIX, GO or BUILD_DIR as needed.'

build:
	mkdir -p "$(BUILD_DIR)"
	$(GO) build -o "$(BUILD_DIR)/gq" ./cmd/gq

test:
	$(GO) test ./...
	$(GO) vet ./...

install: install-bin install-skill
	@printf '%s\n' 'Installed gq and grafana-query skill.' 'Ensure $(BINDIR) is on PATH; start a new agent session to discover the skill.'

install-bin: build
	install -d "$(BINDIR)"
	install -m 0755 "$(BUILD_DIR)/gq" "$(BINDIR)/gq"

install-skill:
	install -d "$(SKILLDIR)/grafana-query"
	install -m 0644 skills/grafana-query/SKILL.md "$(SKILLDIR)/grafana-query/SKILL.md"
