SHELL := /bin/bash

export BIN = "./bin"

export PROJECT = infra
export POSTGRESQL_URL = "postgres://app:p@ssw0rd@localhost:5432/marketplace?sslmode=disable"

all: tidy

tidy:
	go mod tidy
	go mod vendor

fmt:
	go fmt ./...

lint:
	$(info ******************** running lint tools ********************)
	golangci-lint run -v

proto:
	protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative devenv/controller/controller.proto

deployer:
	go run ./deployer/app/main.go

devenv:
	go run ./devenv/server/server.go

migrate-cli:
	migrate -database ${POSTGRESQL_URL} -path domain/data/schema up

migrate:
	go run ./devenv/app/migrate/migrate.go

test:
	go test -cover -v ./...

clean:
	rm -rf $(BIN)
