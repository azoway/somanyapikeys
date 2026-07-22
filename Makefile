.PHONY: build run test tidy docker release-local clean checksums

APP      := somanyapikeys
CMD      := ./cmd/server
BIN_DIR  := bin
DIST_DIR := dist
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE     ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS  := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

# Common release targets (GOOS/GOARCH).
PLATFORMS := \
	linux/amd64 \
	linux/arm64 \
	darwin/amd64 \
	darwin/arm64 \
	windows/amd64 \
	windows/arm64

build:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/$(APP) $(CMD)

# Tokens optional: leave unset for first-run auto-generation (see data/credentials.txt).
run: build
	./$(BIN_DIR)/$(APP)

test:
	go test ./...

tidy:
	go mod tidy

docker:
	docker compose up -d --build

# Cross-compile release archives into dist/ (same layout as CI).
release-local: clean
	@mkdir -p $(DIST_DIR)
	@for platform in $(PLATFORMS); do \
		os=$${platform%/*}; \
		arch=$${platform#*/}; \
		ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		out="$(DIST_DIR)/$(APP)_$(VERSION)_$${os}_$${arch}"; \
		echo "→ $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags="$(LDFLAGS)" -o "$$out/$(APP)$$ext" $(CMD); \
		cp LICENSE README.md "$$out/"; \
		if [ "$$os" = "windows" ]; then \
			(cd $(DIST_DIR) && zip -qr "$(APP)_$(VERSION)_$${os}_$${arch}.zip" "$(APP)_$(VERSION)_$${os}_$${arch}"); \
		else \
			tar -C $(DIST_DIR) -czf "$(DIST_DIR)/$(APP)_$(VERSION)_$${os}_$${arch}.tar.gz" "$(APP)_$(VERSION)_$${os}_$${arch}"; \
		fi; \
		rm -rf "$$out"; \
	done
	@$(MAKE) checksums
	@echo "Artifacts in $(DIST_DIR)/"

checksums:
	@cd $(DIST_DIR) && \
		(command -v sha256sum >/dev/null && sha256sum *.tar.gz *.zip 2>/dev/null || shasum -a 256 *.tar.gz *.zip 2>/dev/null) \
		> checksums.txt && cat checksums.txt

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR)
