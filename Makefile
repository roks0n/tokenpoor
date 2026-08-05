BINARY := tokenpoor
PKG    := ./cmd/tokenpoor
DIST   := dist

# Install location. Defaults to the XDG per-user bin dir so `make install`
# needs no sudo — just make sure $(BINDIR) is on your PATH. Override for a
# system install, e.g. `make install PREFIX=/usr/local SUDO=sudo`.
PREFIX ?= $(HOME)/.local
BINDIR := $(PREFIX)/bin

# SUDO elevates only the file copy, never the build — running `go` under
# sudo fails when go lives in your user env, not root's PATH. Empty by
# default (no elevation needed for a ~/.local install).
SUDO ?=

# Cross-compiled targets: OS/ARCH pairs. macOS ships arm64 (Apple
# Silicon) and amd64 (Intel); Linux likewise.
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

.PHONY: build build-native install uninstall clean

# build cross-compiles a binary for Linux and macOS into $(DIST)/.
build:
	@mkdir -p $(DIST)
	@for platform in $(PLATFORMS); do \
		os=$${platform%/*}; arch=$${platform#*/}; \
		out=$(DIST)/$(BINARY)-$$os-$$arch; \
		echo "building $$out"; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -o $$out $(PKG) || exit 1; \
	done

# build-native builds a host binary into $(DIST)/ (no cross-compilation).
build-native:
	@mkdir -p $(DIST)
	@CGO_ENABLED=0 go build -o $(DIST)/$(BINARY) $(PKG)

# install puts the binary on $(BINDIR) (default ~/.local/bin) so it is on
# the PATH. The build runs as the current user; only the copy is elevated
# via $(SUDO), so `go` is always found even for a system install
# (`make install PREFIX=/usr/local SUDO=sudo`).
install: build-native
	@echo "installing $(BINDIR)/$(BINARY)"
	@$(SUDO) mkdir -p $(BINDIR)
	@$(SUDO) install -m 0755 $(DIST)/$(BINARY) $(BINDIR)/$(BINARY)

uninstall:
	@$(SUDO) rm -f $(BINDIR)/$(BINARY)

clean:
	@rm -rf $(DIST)
