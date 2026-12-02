.DEFAULT_GOAL := help

.PHONY: help check fmt-check test backend-check backend-integration frontend-check agent-check

help:
	@printf '%s\n' 'make check                Run foundation checks' \
		'make fmt-check            Check text formatting' \
		'make test                 Check environment template and ignore rules' \
		'make backend-check        Check Go formatting, vet, test, and build' \
		'make backend-integration  Run PostgreSQL integration tests with the race detector' \
		'make frontend-check       Check formatting, types, lint, tests, and build' \
		'make agent-check          Check Go formatting, vet, agent tests, and build'

check: fmt-check test

fmt-check:
	python3 scripts/check-foundation.py formatting

test:
	python3 scripts/check-foundation.py environment

backend-check:
	cd backend && test -z "$$(gofmt -l .)"
	cd backend && go vet ./...
	cd backend && go test ./...
	cd backend && go build ./...

backend-integration:
	@test -n "$$TEST_DATABASE_URL" || (printf '%s\n' 'Set TEST_DATABASE_URL to a dedicated PostgreSQL test database' >&2; exit 1)
	cd backend && go test -race -count=1 -run '^TestIntegration' ./internal/api

frontend-check:
	cd frontend && npm run format:check
	cd frontend && npm run typecheck
	cd frontend && npm run lint
	cd frontend && npm test
	cd frontend && npm run build

agent-check:
	cd agent && test -z "$$(gofmt -l .)"
	cd agent && go vet ./...
	cd agent && go test -race ./...
	cd agent && go build ./...
