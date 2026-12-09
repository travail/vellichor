.PHONY: setup generate lint

setup:    ## pnpm install
	pnpm install

# Keep request-side defaulted fields optional; list response fields that are always returned under "required".
generate: ## openapi-typescript で型生成
	pnpm openapi-typescript ../spec/openapi.yaml --default-non-nullable false --output src/types/api.ts

lint:     ## OpenAPI spec を redocly で検証
	pnpm redocly lint --config ../redocly.yaml ../spec/openapi.yaml
