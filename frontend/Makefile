.PHONY: setup generate lint

setup:    ## pnpm install
	pnpm install

generate: ## openapi-typescript で型生成
	pnpm openapi-typescript ../spec/openapi.yaml --output src/types/api.ts

lint:     ## OpenAPI spec を redocly で検証
	pnpm redocly lint --config ../redocly.yaml ../spec/openapi.yaml
