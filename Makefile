GOFLAGS := -tags=purego
export GOFLAGS

.PHONY: prepare build test race
prepare:
	go run ./tools/prepare
build:
	go build -trimpath -o bin/oce-go ./cmd/oce-go
test:
	go test ./...
race:
	go test -race ./...
