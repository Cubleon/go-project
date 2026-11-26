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
	go tool swag init -g main.go -d ./cmd/api,./internal/handler,./internal/order --parseInternal --outputTypes json,yaml -o docs

check: fmt vet test build
