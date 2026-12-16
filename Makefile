# Makefile for developing the Nextcloud Terraform provider
#
# Main commands:
#   make build    - Build the provider
#   make test     - Run unit tests (no Nextcloud needed)
#   make testacc  - Run acceptance tests (requires a THROWAWAY Nextcloud)
#   make docs     - Regenerate docs/ (commit the result)

# No C compiler on the dev workspace, and a static binary is what we want
# for a provider anyway — every target below needs this, not just build.
export CGO_ENABLED=0

BINARY_NAME=terraform-provider-nextcloud

.PHONY: build test testacc fmt vet lint deps docs help

build:
	go build -o $(BINARY_NAME)

test:
	go test -v -cover ./...

# Required environment variables (see internal/provider/provider_test.go):
#   NEXTCLOUD_ENDPOINT - root URL, e.g. https://nextcloud-test.example.com
#   NEXTCLOUD_USERNAME - an administrator of that instance
#   NEXTCLOUD_PASSWORD - its (app) password
testacc:
	TF_ACC=1 go test -v ./... -timeout 120m

fmt:
	gofmt -w .

vet:
	go vet ./...

lint:
	golangci-lint run

deps:
	go mod tidy
	go mod download

docs:
	go generate ./...

help:
	@echo "Available commands:"
	@echo "  make build    - Build the provider"
	@echo "  make test     - Run unit tests"
	@echo "  make testacc  - Run acceptance tests (throwaway instance only)"
	@echo "  make docs     - Regenerate documentation"
	@echo "  make fmt      - Format the code"
	@echo "  make vet      - Run go vet"
	@echo "  make deps     - Tidy and download dependencies"
