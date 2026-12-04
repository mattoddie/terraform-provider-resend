.PHONY: build install test testacc testacc-real sweep lint docs validate-examples fmt

build:
	go build ./...

# Installs the provider into $(go env GOBIN) or $(go env GOPATH)/bin for
# dev_overrides (see CONTRIBUTING.md).
install:
	go install .

test:
	go test ./... -count=1

# Always against the in-process fake, even with RESEND_API_KEY exported: the
# real API is used only with RESEND_ACC_REAL=1, which this clears.
testacc:
	RESEND_ACC_REAL= TF_ACC=1 go test ./internal/... -count=1 -timeout 60m

testacc-real:
	@test -n "$$RESEND_API_KEY" || { echo "RESEND_API_KEY must be set"; exit 1; }
	RESEND_ACC_REAL=1 TF_ACC=1 go test ./internal/... -count=1 -timeout 60m

# Deletes tfacc-* objects left by failed real-API test runs.
sweep:
	@test -n "$$RESEND_API_KEY" || { echo "RESEND_API_KEY must be set"; exit 1; }
	RESEND_ACC_REAL=1 go test ./internal/services/... -count=1 -sweep=all -timeout 30m

lint:
	go tool golangci-lint run

docs:
	go tool tfplugindocs generate --provider-name resend

validate-examples:
	scripts/validate-examples.sh

fmt:
	gofmt -s -w .
	terraform fmt -recursive examples
