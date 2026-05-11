.PHONY: build test test-go test-node

build:
	go build -o dist/terraforetell ./cmd/terraforetell

test: test-go test-node

test-go:
	go test ./...

test-node:
	npm test
