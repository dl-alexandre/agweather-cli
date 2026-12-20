.PHONY: build test
build:
	go build -o build/agweather ./cmd/agweather

test:
	go test -race ./...
	go test -race github.com/dl-alexandre/agweather-go/...
