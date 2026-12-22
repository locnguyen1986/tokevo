# Tokevo CLI Makefile.
#
# Wraps the cargo build so cross-Makefile callers (the root Makefile, CI) have
# a stable target surface and don't have to know about cargo flags. The target
# names are a frozen contract — external callers invoke them by name.
#
# Targets:
#   install         - Fetch cargo dependencies. Implicit dep of every build*.
#   build           - Build for the host platform only into dist/.
#   build-all       - Build every target the host toolchain can reach. The full
#                     five-platform release matrix (linux x64/arm64, macOS
#                     x64/arm64, windows x64) is produced by CI
#                     (.github/workflows/release.yml) on native runners.
#   build-linux-x64 - Build the static linux-x64 binary into dist/ (musl).
#   build-windows   - Build windows-x64 .exe and also copy to dist/tokevo.exe.
#   build-band      - Build the host binary for one deployment band into dist/:
#                     `make build-band BAND=stag` -> dist/tokevo-stag(.exe).
#                     The band is compiled in (TOKEVO_CLI_BAND, see build.rs) AND
#                     carried by the file name, so the binary targets
#                     api-stag.example.com with ~/.tokevo-stag however it is invoked.
#   build-bands     - build-band for prod, dev and stag: dist/tokevo,
#                     dist/tokevo-dev, dist/tokevo-stag (isolated per band).
#   clean           - Remove dist/ and cargo build artifacts.

DIST_DIR     ?= dist
CARGO        ?= cargo
LINUX_TARGET := x86_64-unknown-linux-musl
LINUX_BINARY := tokevo-linux-x64
# Deployment band for build-band: prod | dev | stag (src/band.rs).
BAND         ?= prod
ifeq ($(BAND),prod)
BAND_SUFFIX :=
else
BAND_SUFFIX := -$(BAND)
endif

ifeq ($(OS),Windows_NT)
HOST_BINARY := tokevo-windows-x64.exe
HOST_EXE    := tokevo.exe
else
UNAME_S := $(shell uname -s)
UNAME_M := $(shell uname -m)
ifeq ($(UNAME_S),Darwin)
ifeq ($(UNAME_M),arm64)
HOST_BINARY := tokevo-darwin-arm64
else
HOST_BINARY := tokevo-darwin-x64
endif
else
ifneq (,$(filter $(UNAME_M),aarch64 arm64))
HOST_BINARY := tokevo-linux-arm64
else
HOST_BINARY := tokevo-linux-x64
endif
endif
HOST_EXE := tokevo
endif

.PHONY: install build build-all build-band build-bands build-linux-x64 build-windows clean

install:
	@$(CARGO) fetch

build: install
	@$(CARGO) build --release
	@mkdir -p $(DIST_DIR)
	@cp target/release/$(HOST_EXE) $(DIST_DIR)/$(HOST_BINARY)
	@echo "  CLI binary: $(DIST_DIR)/$(HOST_BINARY)"

# One band, host platform. The band is passed to build.rs through the
# environment; cargo re-links when it changes (rerun-if-env-changed).
build-band: install
	@echo "Building Tokevo CLI for band '$(BAND)'..."
	@TOKEVO_CLI_BAND=$(BAND) $(CARGO) build --release
	@mkdir -p $(DIST_DIR)
ifeq ($(OS),Windows_NT)
	@cp target/release/tokevo.exe $(DIST_DIR)/tokevo$(BAND_SUFFIX).exe
	@echo "  CLI binary: $(DIST_DIR)/tokevo$(BAND_SUFFIX).exe"
else
	@cp target/release/tokevo $(DIST_DIR)/tokevo$(BAND_SUFFIX)
	@echo "  CLI binary: $(DIST_DIR)/tokevo$(BAND_SUFFIX)"
endif

build-bands:
	@$(MAKE) build-band BAND=prod
	@$(MAKE) build-band BAND=dev
	@$(MAKE) build-band BAND=stag

build-all: build
	@echo "  build-all: built the host target ($(HOST_BINARY))."
	@echo "  The full release matrix is built by CI (.github/workflows/release.yml)."

build-linux-x64: install
	@echo "Building Tokevo CLI for linux-x64 ($(LINUX_TARGET))..."
	@rustup target add $(LINUX_TARGET) >/dev/null 2>&1 || true
	@$(CARGO) build --release --target $(LINUX_TARGET)
	@mkdir -p $(DIST_DIR)
	@cp target/$(LINUX_TARGET)/release/tokevo $(DIST_DIR)/$(LINUX_BINARY)
	@echo "  CLI binary: $(DIST_DIR)/$(LINUX_BINARY)"

build-windows: install
	@echo "Building Tokevo CLI for windows-x64..."
ifeq ($(OS),Windows_NT)
	@$(CARGO) build --release --target x86_64-pc-windows-msvc
	@powershell -NoProfile -Command "New-Item -ItemType Directory -Force '$(DIST_DIR)' | Out-Null; Copy-Item -Path 'target/x86_64-pc-windows-msvc/release/tokevo.exe' -Destination '$(DIST_DIR)/tokevo-windows-x64.exe' -Force; Copy-Item -Path '$(DIST_DIR)/tokevo-windows-x64.exe' -Destination '$(DIST_DIR)/tokevo.exe' -Force"
else
	@command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1 || { \
	  echo "  x86_64-w64-mingw32-gcc not found — install mingw-w64 to cross-build"; \
	  echo "  (Debian/Ubuntu: sudo apt-get install mingw-w64; macOS: brew install mingw-w64)."; \
	  echo "  CI builds Windows natively on windows-latest (release.yml)."; \
	  exit 1; }
	@rustup target add x86_64-pc-windows-gnu >/dev/null 2>&1 || true
	@$(CARGO) build --release --target x86_64-pc-windows-gnu
	@mkdir -p $(DIST_DIR)
	@cp target/x86_64-pc-windows-gnu/release/tokevo.exe $(DIST_DIR)/tokevo-windows-x64.exe
	@cp $(DIST_DIR)/tokevo-windows-x64.exe $(DIST_DIR)/tokevo.exe
endif
	@echo "  CLI binary: $(DIST_DIR)/tokevo.exe (and tokevo-windows-x64.exe)"

clean:
	@$(CARGO) clean
	@rm -rf $(DIST_DIR)
	@echo "  $(DIST_DIR) removed"


# ============================================================================
# Help
# ============================================================================
.PHONY: help
help: ## List the targets in this Makefile
	@sed -n '/^#/p;/^[^#]/q' $(firstword $(MAKEFILE_LIST)) | sed 's/^# \{0,1\}//'
	@echo "Targets:"
	@grep -hE '^[a-zA-Z0-9][a-zA-Z0-9_.-]*:' $(firstword $(MAKEFILE_LIST)) | grep -v -E '^[A-Za-z_]+ ?[:+?]?=' | cut -d: -f1 | sort -u | column -c 100 | sed 's/^/  /'
