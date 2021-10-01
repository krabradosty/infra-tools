SHELL := /bin/bash

export BIN = "./bin"

export PROJECT = infra
export POSTGRESQL_URL = "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"

all: tidy

tidy:
	go mod tidy
	go mod vendor

fmt:
	go fmt ./...

lint:
	$(info ******************** running lint tools ********************)
	golangci-lint run -v

proto_original:
	protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative devenv/rpc/controller/controller.proto
proto:
	protoc --proto_path=./vendor --proto_path=. --go_out=paths=source_relative:. --go-grpc_out=paths=source_relative:. --govalidators_out=paths=source_relative:. devenv/rpc/controller/controller.proto
	protoc --proto_path=./vendor --proto_path=. --go_out=paths=source_relative:. --go-grpc_out=paths=source_relative:. --govalidators_out=paths=source_relative:. devenv/rpc/errdetails/errdetails.proto

deployer:
	go run ./deployer/app/main.go

devenv:
	go run ./devenv/server/server.go

migrate-cli:
	migrate -database ${POSTGRESQL_URL} -path ./devenv/state/schema up

migrate:
	go run ./devenv/app/migrate/migrate.go

test:
	GOMAXPROCS=4 go test -cover -parallel 4 -v ./devenv/state ./devenv/rpc ./deployer/dep ./foundation/telegram ./foundation/textwrap

clean:
	rm -rf $(BIN)

build:
	go build -o $(BIN)/deployer/ ./deployer/app/...
	go build -o $(BIN)/devenv/ ./devenv/app/...

build-prod:
	go build -ldflags "-s -w" -o $(BIN)/deployer/ ./deployer/app/...
	go build -ldflags "-s -w" -o $(BIN)/devenv/ ./devenv/app/...