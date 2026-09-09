build:
	mkdir -p dist
	go build -o dist/dl-go .

test:
	go test ./...

format:
	gofmt -w .
