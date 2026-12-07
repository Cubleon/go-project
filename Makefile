.PHONY: run build test test-integration cover fmt vet swagger check migrate-up migrate-down

run:
	go run ./cmd/api

build:
	go build ./...

test:
	go test ./...

test-integration:
	test -n "$$TEST_DATABASE_URL"
	go test -count=1 ./internal/repository/postgres

migrate-up:
	test -n "$$DATABASE_URL"
	migrate -path migrations -database "$$DATABASE_URL" up

migrate-down:
	test -n "$$DATABASE_URL"
	migrate -path migrations -database "$$DATABASE_URL" down 1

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
