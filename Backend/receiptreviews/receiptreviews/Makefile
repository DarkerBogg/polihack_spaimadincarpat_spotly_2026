# Build helpers. On Windows without make, use build.ps1.
# The binary is pure Go (CGO_ENABLED=0), so every target cross-compiles
# from any machine with no extra toolchain.

VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64

.PHONY: build all test tidy run

build:            ## binary for this machine
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/server ./cmd/server

all:              ## binaries for all six OS/CPU targets in bin/
	@for t in $(TARGETS); do \
	  os=$${t%/*}; arch=$${t#*/}; ext=""; [ $$os = windows ] && ext=".exe"; \
	  echo "building $$os/$$arch"; \
	  GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" \
	    -o bin/server-$$os-$$arch$$ext ./cmd/server || exit 1; \
	done

test:
	go vet ./... && go test -race ./...

tidy:             ## run once after cloning to create go.sum
	go mod tidy

run: build
	./bin/server -config config.jsonc
