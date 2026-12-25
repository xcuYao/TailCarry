VERSION ?= 0.14.3
LDFLAGS = -s -w -X main.version=$(VERSION)

.PHONY: desktop test vet dist clean

desktop:
	go build -ldflags "$(LDFLAGS)" -o tailcarry-desktop ./cmd/tailcarry-desktop

vet:
	go vet ./...

test:
	go test ./... -race

dist:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/tailcarry-desktop-darwin-arm64 ./cmd/tailcarry-desktop
	bash scripts/package-macos-dmg.sh dist/tailcarry-desktop-darwin-arm64 dist/tailcarry-desktop-macos-arm64.dmg $(VERSION)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS) -H=windowsgui" -o dist/tailcarry-desktop-windows-amd64.exe ./cmd/tailcarry-desktop

clean:
	rm -rf tailcarry tailcarry-desktop tsdrop tsdrop-desktop dist
