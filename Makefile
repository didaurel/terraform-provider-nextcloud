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
#
# The tests drive a real CLI: terraform if installed, otherwise OpenTofu
# (>= 1.11 either way, for write-only attributes). Without either on the
# PATH, terraform-plugin-testing tries to DOWNLOAD Terraform instead.
# Override with TF_ACC_TERRAFORM_PATH=/path/to/binary.
TF_ACC_TERRAFORM_PATH ?= $(shell command -v terraform 2>/dev/null || command -v tofu 2>/dev/null)
export TF_ACC_TERRAFORM_PATH
# The test configs have no required_providers, so "nextcloud" resolves to
# hashicorp/nextcloud. terraform-plugin-testing's default namespace "-"
# (a Terraform 0.12/0.13 leftover) is rejected by OpenTofu's init:
# 'The legacy provider namespace "-" can be used only with hostname
# registry.opentofu.org'. Harmless for Terraform.
TF_ACC_PROVIDER_NAMESPACE ?= hashicorp
export TF_ACC_PROVIDER_NAMESPACE

testacc:
	@test -n "$(TF_ACC_TERRAFORM_PATH)" || { echo "Neither terraform nor tofu found on the PATH."; exit 1; }
	@echo "Using $(TF_ACC_TERRAFORM_PATH) ($$($(TF_ACC_TERRAFORM_PATH) version | head -1))"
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
