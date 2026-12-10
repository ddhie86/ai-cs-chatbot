# SPDX-License-Identifier: MIT
# Copyright (c) 2026 Dedy Setiawan
ENV=set -a; . ./.env; set +a;
db:
	docker compose up -d --wait
seed:
	$(ENV) go run ./cmd/seeder
api:
	$(ENV) go run ./cmd/api
api-container:
	docker compose up -d --build --wait api
web:
	cd web && npm install && npm run dev
test:
	go test ./...
