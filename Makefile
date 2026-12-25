GOFLAGS := -tags=purego
ifeq ($(ADMIN),official)
GOFLAGS := -tags=purego,oce_admin
endif
CGO_ENABLED := 1
export GOFLAGS CGO_ENABLED
bundle := internal/native/assets/$(shell go env GOOS)-$(shell go env GOARCH).zip

.PHONY: prepare build test race admin
prepare: $(bundle)
$(bundle): tools/prepare/main.go
	go run ./tools/prepare
build: prepare
	go build -trimpath -o bin/oce-go ./cmd/oce-go
test: prepare
	go test ./...
race: prepare
	go test -race ./...

admin:
	test -f oce-admin/package-lock.json
	npm ci --ignore-scripts --no-audit --no-fund --prefix oce-admin
	VITE_BASE_PATH=/ui/ npm --prefix oce-admin run build -- --outDir "$(CURDIR)/internal/api/official"
