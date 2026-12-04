.PHONY: all build run test race vet fmt clean

ADDR ?= 127.0.0.1:8787

all: build

fmt:
	gofmt -w .

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race ./...

build:
	go build -o bin/plugin-perm-server .

run:
	PERM_ADDR=$(ADDR) go run .

clean:
	rm -rf bin
