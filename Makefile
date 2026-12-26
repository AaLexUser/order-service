SWAG := go run github.com/swaggo/swag/cmd/swag@v1.16.6
BUF := go run github.com/bufbuild/buf/cmd/buf@v1.76.0

.PHONY: run migrate-up migrate-down build test race cover fmt vet check swagger proto

run:
	go run ./cmd/api

migrate-up:
	go run ./cmd/migrate up

migrate-down:
	go run ./cmd/migrate down

build:
	go build ./...

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test ./internal/... -coverprofile=coverage.out
	go tool cover -func=coverage.out

fmt:
	gofmt -w .

vet:
	go vet ./...

check: fmt vet test build

swagger:
	$(SWAG) init -g main.go -d cmd/api,internal/handler,internal/httpx,internal/order -o docs
	$(SWAG) init -g main.go -d cmd/gateway,internal/gateway,internal/httpx,internal/order -o docs/gateway --instanceName gateway

proto:
	$(BUF) lint
	$(BUF) generate
