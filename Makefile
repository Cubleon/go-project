.PHONY: run run-orders build test test-race test-integration cover fmt vet swagger proto check migrate-up migrate-down

run:
	go run ./cmd/api

run-orders:
	go run ./cmd/orders

build:
	go build ./...

test:
	go test ./...

test-race:
	go test -race ./...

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
	swag init --parseFuncBody -g main.go -d cmd/api,internal/handler,internal/order -o docs

proto:
	protoc -I proto --go_out=. --go_opt=module=example.com/order-service \
		--go-grpc_out=. --go-grpc_opt=module=example.com/order-service proto/order/v1/orders.proto

check: fmt vet test test-race build
