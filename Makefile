BINARY := bin/t3-factory
VERSION ?= 0.1.0
LDFLAGS := -s -w -X github.com/jusso-dev/t3-software-factory/internal/config.Version=$(VERSION)

.PHONY: build build-web build-go build-linux-amd64 build-linux-arm64 test vet clean

build: build-web build-go

build-web:
	pnpm build:web

build-go:
	mkdir -p bin
	go build -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/t3-factory

build-linux-amd64:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="$(LDFLAGS)" -o bin/t3-factory-linux-amd64 ./cmd/t3-factory

build-linux-arm64:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="$(LDFLAGS)" -o bin/t3-factory-linux-arm64 ./cmd/t3-factory

test:
	go test -race ./...

vet:
	go vet ./...

clean:
	rm -rf bin dist/web web/dist
