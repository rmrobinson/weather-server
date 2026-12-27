.PHONY: build test lint fmt vuln check

build:
	go build -o weatherd ./cmd/weather

test:
	go test -race ./...

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

# Everything CI runs.
check: build test lint vuln
	./scripts/check-tracked-files.sh
	go mod tidy -diff
	go vet ./...
