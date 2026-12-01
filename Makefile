.PHONY: run build test test-cover lint fmt migrate-up migrate-down migrate-status swagger docker-up docker-down
run:
	go run ./cmd/api
build:
	go build -o bin/micro_anime ./cmd/api
test:
	go test ./...
test-cover:
	go test ./... -coverprofile=coverage.out
	go tool cover -func=coverage.out
lint:
	golangci-lint run
fmt:
	gofmt -w cmd internal api tests
migrate-up:
	goose -dir migrations postgres "$(DATABASE_URL)" up
migrate-down:
	goose -dir migrations postgres "$(DATABASE_URL)" down
migrate-status:
	goose -dir migrations postgres "$(DATABASE_URL)" status
swagger:
	go test ./tests/contract
docker-up:
	docker compose up --build -d
docker-down:
	docker compose down
