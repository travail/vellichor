.PHONY: setup generate lint typecheck test test-coverage build dev

setup:    ## pnpm install
	pnpm install

# Keep request-side defaulted fields optional; list response fields that are always returned under "required".
generate: ## Generate TypeScript types with openapi-typescript
	pnpm openapi-typescript ../spec/openapi.yaml --default-non-nullable false --output src/types/api.ts

lint:     ## Run ESLint and lint the OpenAPI spec with redocly
	pnpm eslint .
	pnpm redocly lint --config ../redocly.yaml ../spec/openapi.yaml

# tsc -b so that vite.config.ts (tsconfig.node.json) is checked too.
typecheck:
	pnpm tsc -b

test:
	pnpm vitest run

test-coverage: ## Run tests with v8 coverage report
	pnpm vitest run --coverage

build:
	pnpm vite build

dev:      ## Run the Vite dev server (forwards /api to the backend)
	pnpm vite
