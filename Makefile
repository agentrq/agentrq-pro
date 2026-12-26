# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# AgentRQ's own dev targets, with the add-ons here built in. The server is
# built from this module (so the add-ons resolve) and runs from the
# submodule's backend/cmd/server, as `make dev` in AgentRQ runs it.

.PHONY: dev backend frontend install link stop

SERVER_DIR := agentrq/backend/cmd/server

# Start the backend and the frontend dev server, add-ons included
dev: link
	@echo "Starting AgentRQ Pro Development Environment..."
	@$(MAKE) -j 2 backend frontend

# Install the submodule and the frontend's dependencies
install:
	@git submodule update --init
	@cd agentrq/frontend && npm ci

# Build the add-ons into the submodule
link:
	@[ -f agentrq/backend/go.mod ] || git submodule update --init
	@[ -d agentrq/frontend/node_modules ] || (cd agentrq/frontend && npm ci)
	@sh scripts/link.sh

backend:
	@echo "Starting Backend..."
	-@lsof -ti:3000,3001 | xargs kill -9 2>/dev/null || true
	@set -eu; go build -o $(SERVER_DIR)/agentrq_binary github.com/agentrq/agentrq/backend/cmd/server; \
		cd $(SERVER_DIR); mkdir -p _storage; \
		if [ "$${ENV:-development}" = development ] && [ -z "$${AGENTRQ_AUTH_JWT_SECRET:-}" ]; then \
			if [ ! -s .env.jwt-secret ]; then \
				(umask 077 && openssl rand -base64 32 > .env.jwt-secret); \
			fi; \
			chmod 600 .env.jwt-secret; \
			AGENTRQ_AUTH_JWT_SECRET="$$(cat .env.jwt-secret)"; \
			export AGENTRQ_AUTH_JWT_SECRET; \
		fi; \
		if [ "$${ENV:-development}" = development ]; then \
			key="$$(go run ../devkey .env.secrets-key | grep -Ex '[0-9a-f]{32}' || true)"; \
			if [ -n "$$key" ]; then \
				AGENTRQ_SECRETS_ENCRYPTION_KEY="$$key"; \
				export AGENTRQ_SECRETS_ENCRYPTION_KEY; \
			fi; \
		fi; \
		./agentrq_binary

frontend:
	@echo "Waiting for backend on port 3000..."
	@until curl -s http://localhost:3000 > /dev/null; do sleep 1; done
	@echo "Starting Frontend..."
	-@lsof -ti:5173 | xargs kill -9 2>/dev/null || true
	@cd agentrq/frontend && npm run dev

stop:
	@$(MAKE) -C agentrq stop
