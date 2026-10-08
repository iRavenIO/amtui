# One self-contained binary per platform, no cgo.
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GOFLAGS_REL = -trimpath -ldflags "-s -w -X main.version=$(VERSION)"
TARGETS     = darwin-arm64 darwin-amd64 linux-arm64 linux-amd64

.PHONY: build test vet dist clean

build:
	go build -o amtui .

test:
	go test -count=1 ./...

vet:
	for t in $(TARGETS); do GOOS=$${t%-*} GOARCH=$${t#*-} CGO_ENABLED=0 go vet ./... || exit 1; done

dist:
	mkdir -p dist
	for t in $(TARGETS); do \
		GOOS=$${t%-*} GOARCH=$${t#*-} CGO_ENABLED=0 go build $(GOFLAGS_REL) -o dist/amtui-$$t . || exit 1; \
	done
	ls -l dist

clean:
	rm -rf dist amtui
