.PHONY: build test check clean

build:
	go build -o dist/terraforetell ./cmd/terraforetell

test:
	go test ./...

check:
	go vet ./...
	go test ./...

clean:
	rm -rf dist
