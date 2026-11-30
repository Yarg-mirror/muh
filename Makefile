BINARY := bin/uchat

.PHONY: all build run vet test clean

all: build

build:
	mkdir -p bin
	go build -o $(BINARY) ./src

run: build
	./$(BINARY)

vet:
	go vet ./src/...

test:
	go test ./src/...

clean:
	rm -rf ./bin
