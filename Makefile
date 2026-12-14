BINDIR := bin
BINARY := $(BINDIR)/uchat

PLATFORMS := linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 \
             windows-amd64 windows-arm64

all: $(PLATFORMS)

build:
	mkdir -p $(BINDIR)
	CGO_ENABLED=0 go build -trimpath -o $(BINARY) ./src

# Cross-compile: make <goos>-<goarch>, e.g. make windows-amd64
$(PLATFORMS): %:
	mkdir -p $(BINDIR)
	GOOS=$(word 1,$(subst -, ,$@)) \
	GOARCH=$(word 2,$(subst -, ,$@)) \
	CGO_ENABLED=0 go build -trimpath \
		-o $(BINDIR)/uchat-$@$(if $(filter windows-%,$@),.exe) ./src

run: build
	./$(BINARY)

vet:
	go vet ./src/...

staticcheck:
	staticcheck ./src/...

test:
	go test -race ./src/...

test-js:
	@if command -v bun >/dev/null 2>&1; then \
		bun src/web/stream_action.test.js && bun src/web/pages.test.js; \
	elif command -v node >/dev/null 2>&1; then \
		node src/web/stream_action.test.js && node src/web/pages.test.js; \
	else echo "bun/node not found: JS tests skipped (doc/JS-SSE-CHECKLIST.md)"; \
		fi

check: vet staticcheck test test-js

# clean removes the whole bin/ directory, including any databases stored there.
clean:
	rm -rf ./bin

fmt:
	goimports -w ./src

.PHONY: all build run vet staticcheck test test-js check clean fmt $(PLATFORMS)
