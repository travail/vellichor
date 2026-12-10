.PHONY: setup generate lint typecheck test build dev

setup:    ## pnpm install
	pnpm install

# Keep request-side defaulted fields optional; list response fields that are always returned under "required".
generate: ## openapi-typescript で型生成
	pnpm openapi-typescript ../spec/openapi.yaml --default-non-nullable false --output src/types/api.ts

lint:     ## ESLint と、OpenAPI spec の redocly 検証
	pnpm eslint .
	pnpm redocly lint --config ../redocly.yaml ../spec/openapi.yaml

# tsc -b so that vite.config.ts (tsconfig.node.json) is checked too.
typecheck:
	pnpm tsc -b

test:
	pnpm vitest run

build:
	pnpm vite build

dev:      ## Vite の開発サーバ（/api はバックエンドへ転送）
	pnpm vite
