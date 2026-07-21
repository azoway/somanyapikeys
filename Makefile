.PHONY: build run test tidy docker

build:
	go build -ldflags="-s -w" -o bin/somanyapikeys ./cmd/server

run: build
	GATEWAY_TOKEN=$${GATEWAY_TOKEN:-change-me-gateway} \
	ADMIN_TOKEN=$${ADMIN_TOKEN:-change-me-admin} \
	./bin/somanyapikeys

test:
	go test ./...

tidy:
	go mod tidy

docker:
	docker compose up -d --build
