.PHONY: build test test-integration run migrate db-up db-down tidy

build:
	go build -o bin/salon-api ./cmd/api

test:
	go test -race -v ./...

test-integration:
	TEST_DATABASE_URL="postgres://salon_app:salon_app_secret@localhost:5432/salon_saas?sslmode=disable" go test -race -v ./...

run:
	go run ./cmd/api

migrate:
	@for f in migrations/*.up.sql; do \
		echo "Applying $$f..."; \
		sudo -u postgres psql -d salon_saas -v ON_ERROR_STOP=1 < "$$f"; \
	done
	sudo -u postgres psql -d salon_saas -v ON_ERROR_STOP=1 < docker/postgres/grant-app-role.sql

db-up:
	docker compose up -d

db-down:
	docker compose down

tidy:
	go mod tidy
