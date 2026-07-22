.PHONY: build run test tidy docker

build:
	go build -ldflags="-s -w" -o bin/somanyapikeys ./cmd/server

# Tokens optional: leave unset for first-run auto-generation (see data/credentials.txt).
run: build
	./bin/somanyapikeys

test:
	go test ./...

tidy:
	go mod tidy

docker:
	docker compose up -d --build
