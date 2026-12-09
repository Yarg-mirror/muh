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

check: vet staticcheck test

# clean removes only binaries; default databases live in bin/ and are kept.
clean:
	rm -f $(BINDIR)/uchat $(BINDIR)/uchat-*

fmt:
	go fmt ./src/...

.PHONY: all build run vet staticcheck test check clean fmt $(PLATFORMS)
