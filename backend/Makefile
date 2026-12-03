.PHONY: run build tidy test migrate migrate-status

# Run the API (in-memory store unless DATABASE_URL is set).
run:
	go run ./cmd/server

build:
	go build -o bin/server ./cmd/server

tidy:
	go mod tidy

test:
	go test ./...

# Apply pending migrations (embedded in the binary; tracked in
# schema_migrations). Uses DATABASE_URL and, for a shared database such as the
# Portal's Supabase project, DB_SCHEMA=lyceum_api. No psql needed.
#   make migrate                 apply
#   make migrate-status          list applied / pending
migrate:
	go run ./cmd/migrate

migrate-status:
	go run ./cmd/migrate -status
