BIN := openai-ads-mcp
VERSION := $(shell sed -n 's/^const Version = "\(.*\)"/\1/p' internal/ads/version.go)
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
GOFLAGS := -trimpath -ldflags "-s -w"

.PHONY: build test dist clean

build:
	CGO_ENABLED=0 go build $(GOFLAGS) -o $(BIN) ./cmd/openai-ads-mcp

test:
	go vet ./...
	go test -race -count=1 ./...

dist: clean
	@set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; name=$(BIN)_$(VERSION)_$${os}_$${arch}; ext=; \
		[ $$os = windows ] && ext=.exe; \
		mkdir -p dist/$$name; \
		echo "build $$name"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build $(GOFLAGS) -o dist/$$name/$(BIN)$$ext ./cmd/openai-ads-mcp; \
		cp LICENSE README.md dist/$$name/; \
		if [ $$os = windows ]; then (cd dist && zip -qr $$name.zip $$name); \
		else tar -C dist -czf dist/$$name.tar.gz $$name; fi; \
		rm -rf dist/$$name; \
	done
	cd dist && sha256sum * > checksums.txt

clean:
	rm -rf dist $(BIN)
