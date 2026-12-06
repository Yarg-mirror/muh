BINARY := bin/uchat

all: build

build:
	mkdir -p bin
	go build -o $(BINARY) ./src

run: build
	./$(BINARY)

vet:
	go vet ./src/...

staticcheck:
	staticcheck ./src/...

test:
	go test -race ./src/...

check: fmt vet staticcheck test

clean:
	rm -rf ./bin

fmt:
	go fmt ./...