.PHONY: run test test-go test-web build

run:
	go run ./cmd/server -addr :8080

build:
	go build -o bin/server ./cmd/server

test: test-go test-web

test-go:
	go test ./...

test-web:
	node --test web/lib/compliance.test.js
