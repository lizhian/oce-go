GOFLAGS := -tags=purego
CGO_ENABLED := 1
export GOFLAGS CGO_ENABLED
bundle := internal/native/assets/$(shell go env GOOS)-$(shell go env GOARCH).zip

.PHONY: prepare build test race
prepare: $(bundle)
$(bundle): tools/prepare/main.go
	go run ./tools/prepare
build: prepare
	go build -trimpath -o bin/oce-go ./cmd/oce-go
test: prepare
	go test ./...
race: prepare
	go test -race ./...
