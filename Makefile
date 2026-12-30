.PHONY: db-up db-down db-destroy build-backend test-backend test-backend-integration build-frontend test-frontend dev-backend dev-frontend build test check

db-up:
	@test -f .env || { echo "Error: .env file is required (copy from .env.example)" >&2; exit 1; }
	docker compose --env-file .env -f deploy/docker-compose.yml up -d --wait

db-down:
	@test -f .env || { echo "Error: .env file is required (copy from .env.example)" >&2; exit 1; }
	docker compose --env-file .env -f deploy/docker-compose.yml down

db-destroy:
	@test -f .env || { echo "Error: .env file is required (copy from .env.example)" >&2; exit 1; }
	docker compose --env-file .env -f deploy/docker-compose.yml down -v

build-backend:
	cd backend/auth-server && go build ./...

test-backend:
	cd backend/auth-server && go test -race ./...

test-backend-integration:
	cd backend/auth-server && go test -race -tags=integration -count=1 ./internal/infrastructure/postgres/...

build-frontend:
	cd frontend && npm run build

test-frontend:
	cd frontend && npm test

dev-backend:
	@test -f .env || { echo "Error: .env file is required (copy from .env.example)" >&2; exit 1; }
	set -a && . ./.env && set +a && cd backend/auth-server && go run ./cmd/server

dev-frontend:
	cd frontend && npm run dev

build:
	$(MAKE) build-backend
	$(MAKE) build-frontend

test:
	$(MAKE) test-backend
	$(MAKE) test-frontend

check:
	cd backend/auth-server && go vet ./...
	$(MAKE) build
	$(MAKE) test
