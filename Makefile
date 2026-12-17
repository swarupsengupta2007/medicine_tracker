.PHONY: dev-backend dev-frontend build test

dev-backend:
	cd backend && DB_PATH=../data/medtracker.db go run ./cmd/server

dev-frontend:
	cd frontend && npm run dev

test:
	cd backend && go test -v ./...
	cd frontend && npm run build

build:
	cd frontend && npm run build
	cd backend && CGO_ENABLED=0 go build -o bin/medtracker ./cmd/server
