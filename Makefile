.PHONY: up down reset infra run swagger check test cover

up: ## Start everything
	docker compose up --build

down: ## Stop everything and keep the data
	docker compose down

reset: ## Stop everything and delete the data
	docker compose down --volumes

infra: ## Start only the database, Kafka and the migrations
	docker compose up --detach --wait postgres kafka
	docker compose run --rm migrate

run: ## Run the API outside Docker, after "make infra"
	go run ./cmd/api

swagger: ## Write the OpenAPI files again
	go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g cmd/api/main.go --parseInternal --output docs

check: ## Look for formatting and correctness problems
	test -z "$$(gofmt -l .)"
	go vet ./...

test: ## Run every test. The database ones need Docker
	go test -race ./...

cover: ## Show the coverage of each function
	go test -coverpkg=./internal/... -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out
