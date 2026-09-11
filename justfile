run: dev

web-build:
	cd web && bun install --frozen-lockfile && bun run build

web-dev:
	cd web && bun run dev

web-lint:
	cd web && bun run lint

web-test:
	cd web && bun run test

# Install/update git hooks (lefthook: format+lint on pre-commit, tests on pre-push)
hooks:
	cd web && bunx lefthook install

# Run Go backend and Vite frontend dev server together
dev:
	go run . -port=8080 &
	cd web && bun run dev

build: web-build
	mkdir -p dist
	go build -o dist/dl-go .

test:
	go test ./...

lint:
	go vet ./...

format:
	gofmt -w .
	cd web && bun run format
