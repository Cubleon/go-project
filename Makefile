.PHONY: run build test cover fmt vet swagger check

run:
	go run ./cmd/api

build:
	go build ./...

test:
	go test ./...

cover:
	go test ./... -coverprofile=coverage.out
	go tool cover -func=coverage.out

fmt:
	gofmt -w .

vet:
	go vet ./...

swagger:
	swag init -g cmd/api/main.go -o docs

check: fmt vet test build
