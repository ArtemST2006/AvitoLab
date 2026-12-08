# Короткие команды для установки, запуска и проверки проекта.
GO ?= go
ARGS ?=
BINARY ?= bin/trip-service
MIGRATIONS_DIR ?= migrations

# DATABASE_URL и остальные настройки берутся из .env, который создает tripgoctl.
-include .env
export

GOOSE = $(GO) tool goose -dir $(MIGRATIONS_DIR)

.DEFAULT_GOAL := help
.PHONY: help install build run format lint test test-integration generate proto-generate migrate migrate-down migrate-status migrate-create dashboard

help: ## Показать список команд
	@grep -hE '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-15s %s\n", $$1, $$2}'

install: ## Скачать зависимости приложения и локальный линтер
	$(GO) mod download

build: ## Собрать исполняемый файл
	$(GO) build -trimpath -o $(BINARY) ./cmd/service

run: ## Запустить приложение: конфиг из CONFIG_PATH, поверх него переменные из .env, параметры через ARGS
	$(GO) run ./cmd/service $(ARGS)

dashboard: ## Импортировать дашборд Trip Service в Grafana
	@sh observability/grafana/import-dashboard.sh

format: ## Применить gofumpt и goimports
	$(GO) tool golangci-lint fmt

lint: ## Проверить go.mod, форматирование и код линтерами
	$(GO) mod tidy -diff
	$(GO) tool golangci-lint config verify
	$(GO) tool golangci-lint fmt --diff
	$(GO) tool golangci-lint run

test: ## Запустить тесты и показать итоговое покрытие
	@coverage=$$(mktemp); trap 'rm -f "$$coverage"' EXIT; \
		$(GO) test -race -count=2 -coverprofile="$$coverage" ./... && \
		$(GO) tool cover -func="$$coverage" | tail -n 1

test-integration: ## Проверить репозитории и сохранение координат с реальным PostgreSQL
	$(GO) test -race -tags=integration -count=2 ./internal/repository/... ./internal/integration/...

migrate: ## Применить все миграции к DATABASE_URL
	$(GOOSE) postgres "$(DATABASE_URL)" up

migrate-down: ## Откатить последнюю миграцию
	$(GOOSE) postgres "$(DATABASE_URL)" down

migrate-status: ## Показать состояние миграций
	$(GOOSE) postgres "$(DATABASE_URL)" status

migrate-create: ## Создать SQL-миграцию, имя передается через NAME
	@test -n "$(NAME)" || { echo "Укажите имя: make migrate-create NAME=create_trips"; exit 1; }
	$(GOOSE) create $(NAME) sql

generate: proto-generate ## Сгенерировать OpenAPI-код, моки и protobuf
	$(GO) tool oapi-codegen \
		-generate types,chi-server,spec \
		-package api \
		-o internal/generated/api.gen.go \
		contracts/openapi/trip-service.openapi.yaml
	$(GO) generate ./internal/...

proto-generate: ## Сгенерировать Go-код для gRPC-контрактов Trip и Push
	@set -e; \
		plugin_dir=$$(mktemp -d); \
		trap 'rm -rf "$$plugin_dir"' EXIT; \
		$(GO) build -o "$$plugin_dir/" \
			google.golang.org/protobuf/cmd/protoc-gen-go \
			google.golang.org/grpc/cmd/protoc-gen-go-grpc; \
		protoc \
			--plugin=protoc-gen-go="$$plugin_dir/protoc-gen-go" \
			--plugin=protoc-gen-go-grpc="$$plugin_dir/protoc-gen-go-grpc" \
			--go_out=internal/generated --go_opt=paths=source_relative \
			--go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative \
			-I contracts/proto \
			contracts/proto/trip/v1/trip_service.proto \
			contracts/proto/push/v1/push.proto

# TODO: tripgoctl environment start / stop
