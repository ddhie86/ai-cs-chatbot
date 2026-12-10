# AI CS Chatbot (Initial Development)

Copyright (c) 2026 Dedy Setiawan. Licensed under the [MIT License](./LICENSE).

Prerequisites: Go 1.24+, Node 22+, Docker, and a Gemini API key.

```
cp .env.example .env   # Set GEMINI_API_KEY and DB_PASSWORD
go mod download
make db && make seed && make api
make web               # In another terminal, at http://localhost:5173
```

To run the API in a container, use `make api-container`. The local API is available at `http://localhost:8080`.

## Specification and sessions
- The default models match the specification: `gemini-2.5-flash`, `text-embedding-004` (768 dimensions), and a temperature of `0.15`.
- The browser stores a session UUID and a separate random access token. The database stores only the token hash; the token must be sent as `Authorization: Bearer ...` for chat and history requests.
- If the database was created before the token column was added, apply `migrations/002_conversation_access_tokens.sql` to that database. Existing conversations without a token must be restarted.
- `TRUSTED_PROXIES` accepts a comma-separated list of trusted proxy CIDRs. The `X-Forwarded-For` header is ignored unless the connection comes from one of those proxies.
- PostgreSQL/SSE integration tests can be run against a separate test database by setting `TEST_DATABASE_URL` before running `go test ./...`.

## Follow-up work
- Calibrate the `0.65` retrieval threshold using real FAQs and queries; general greetings may require a dedicated flow.
- Deterministic prompt-injection matching covers only common patterns. The system instructions remain the primary safeguard and should be evaluated regularly.
- Replace the sample FAQs in `cmd/seeder` with approved operational data before deployment.
