.PHONY: test build-lambda run-local clean

test:
	go test -race -v ./...

build-lambda:
	mkdir -p dist/api dist/poller
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -ldflags="-s -w" -o dist/api/bootstrap ./cmd/api
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -ldflags="-s -w" -o dist/poller/bootstrap ./cmd/poller

run-local:
	STORE_MODE=memory PORT=8082 go run ./cmd/api

clean:
	rm -rf dist .aws-sam
