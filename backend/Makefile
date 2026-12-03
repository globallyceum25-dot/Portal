.PHONY: run build tidy test migrate

# Run the API (in-memory store unless DATABASE_URL is set).
run:
	go run ./cmd/server

build:
	go build -o bin/server ./cmd/server

tidy:
	go mod tidy

test:
	go test ./...

# Apply the schema. Requires psql and DATABASE_URL, e.g.:
#   make migrate DATABASE_URL=postgres://lyceum:lyceum@localhost:5432/lyceum_connect?sslmode=disable
migrate:
	for f in db/migrations/*.sql; do echo "→ $$f"; psql -v ON_ERROR_STOP=1 "$(DATABASE_URL)" -f "$$f" || exit 1; done
