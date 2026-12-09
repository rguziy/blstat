# blstat build automation.
#
#   make                 show the list of targets (same as "make list")
#   make build           build for the host into dist/blstat
#   make all             cross-compile every target, create zip archives and SHA256SUMS
#   make linux-armv7     build a single target (see "make list")
#   make test            run vet and the test suite
#   make demo            run the host build with made-up stations (no Bluetooth needed)
#   make VERSION=1.0.0   override the version embedded into the binary
#
# All builds are static, pure Go (CGO_ENABLED=0). Archives are created with
# the "zip" tool, which must be installed.

MODULE  := github.com/rguziy/blstat
VERSION ?= 1.0.0
DIST    := dist
LDFLAGS := -s -w -X $(MODULE)/internal/version.Version=$(VERSION)

export CGO_ENABLED := 0

# Linux (BlueZ over D-Bus) and Windows (WinRT) are supported. macOS needs
# cgo for CoreBluetooth, so build it on a Mac with: CGO_ENABLED=1 go build ./cmd/blstat
TARGETS := linux-amd64 linux-arm64 linux-armv6 linux-armv7 \
           windows-amd64 windows-arm64

.DEFAULT_GOAL := list

.PHONY: list help build all test vet demo checksums tidy clean package $(TARGETS)

list help:
	@echo "blstat $(VERSION) - make targets"
	@echo ""
	@echo "  list, help      Show this list (default target)"
	@echo "  build           Build for this host into $(DIST)/blstat"
	@echo "  all             Cross-compile every target below, create zip archives and SHA256SUMS"
	@echo "  test            Run go vet and go test"
	@echo "  vet             Run go vet"
	@echo "  demo            Build and run with made-up stations (no Bluetooth needed)"
	@echo "  checksums       Write $(DIST)/SHA256SUMS for the archives of VERSION"
	@echo "  tidy            Run go mod tidy (creates go.sum on the first run)"
	@echo "  clean           Remove $(DIST)/"
	@echo ""
	@echo "Cross-compile a single target (zip archive in $(DIST)/):"
	@for t in $(TARGETS); do echo "  $$t"; done
	@echo ""
	@echo "Override the version with: make VERSION=x.y.z <target>"

go.sum: go.mod
	go mod tidy

tidy:
	go mod tidy

build: go.sum
	@mkdir -p $(DIST)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/blstat ./cmd/blstat

all: go.sum $(TARGETS) checksums

vet: go.sum
	go vet ./...

test: vet
	go test ./...

demo: build
	$(DIST)/blstat --demo -v

# Each platform target re-invokes make with the platform variables set.
linux-amd64: ; @$(MAKE) --no-print-directory package GOOS=linux GOARCH=amd64 SUFFIX=linux_amd64
linux-arm64: ; @$(MAKE) --no-print-directory package GOOS=linux GOARCH=arm64 SUFFIX=linux_arm64
linux-armv6: ; @$(MAKE) --no-print-directory package GOOS=linux GOARCH=arm GOARM=6 SUFFIX=linux_armv6
linux-armv7: ; @$(MAKE) --no-print-directory package GOOS=linux GOARCH=arm GOARM=7 SUFFIX=linux_armv7
windows-amd64: ; @$(MAKE) --no-print-directory package GOOS=windows GOARCH=amd64 SUFFIX=windows_amd64
windows-arm64: ; @$(MAKE) --no-print-directory package GOOS=windows GOARCH=arm64 SUFFIX=windows_arm64

EXE     = $(if $(filter windows,$(GOOS)),.exe,)
ARCHIVE = $(DIST)/blstat_$(VERSION)_$(SUFFIX).zip
STAGE   = $(DIST)/.stage/$(SUFFIX)

# Internal: build one platform and wrap binary + README + LICENSE in a zip.
# The plain binary is also kept in dist/bin/ (used by CI smoke tests).
package:
	@test -n "$(GOOS)" || { echo "use one of: $(TARGETS)"; exit 1; }
	@echo "==> $(GOOS)/$(GOARCH)$(if $(GOARM), v$(GOARM)) $(VERSION)"
	@rm -rf "$(STAGE)" "$(ARCHIVE)"
	@mkdir -p "$(STAGE)" "$(DIST)/bin"
	GOOS=$(GOOS) GOARCH=$(GOARCH) GOARM=$(GOARM) go build -trimpath -ldflags "$(LDFLAGS)" -o "$(STAGE)/blstat$(EXE)" ./cmd/blstat
	@cp "$(STAGE)/blstat$(EXE)" "$(DIST)/bin/blstat_$(SUFFIX)$(EXE)"
	@cp README.md LICENSE "$(STAGE)/"
	@cd "$(STAGE)" && zip -q -9 "$(CURDIR)/$(ARCHIVE)" "blstat$(EXE)" README.md LICENSE
	@rm -rf "$(STAGE)"
	@rmdir "$(DIST)/.stage" 2>/dev/null || true

checksums:
	@cd $(DIST) && { sha256sum blstat_$(VERSION)_*.zip 2>/dev/null || shasum -a 256 blstat_$(VERSION)_*.zip; } > SHA256SUMS
	@echo "==> $(DIST)/SHA256SUMS"

clean:
	rm -rf $(DIST)
