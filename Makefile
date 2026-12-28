.PHONY: web build test lint clean docker-hub docker-agent docker-agent-cf

web:
	cd web && pnpm install --frozen-lockfile && pnpm build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob ./cmd/mihob
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob-agent ./cmd/mihob-agent

test:
	go test -race -cover -v ./...

lint:
	golangci-lint run
	pnpm --dir web check

docker-hub:
	docker build -f deploy/Dockerfile.hub -t mihob-hub:latest .

docker-agent:
	docker build -f deploy/Dockerfile.agent --target standard -t mihob-agent:latest .

docker-agent-cf:
	docker build -f deploy/Dockerfile.agent --target cf -t mihob-agent:latest-cf .

clean:
	rm -rf bin mihob mihob.exe web/dist
