run: dev

web-build:
	cd web && bun install --frozen-lockfile && bun run build

web-dev:
	cd web && bun run dev

web-lint:
	cd web && bun run lint

# Run Go backend and Vite frontend dev server together
dev:
	go run . -port=8080 &
	cd web && bun run dev

build: web-build
	mkdir -p dist
	go build -o dist/dl-go .

test:
	go test ./...

format:
	gofmt -w .
	cd web && bun run format
