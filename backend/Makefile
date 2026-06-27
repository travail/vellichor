.PHONY: setup generate

setup:    ## Go ツール (ogen) を go.mod の tool 定義からインストール
	go get tool github.com/ogen-go/ogen/cmd/ogen

generate: ## ogen で Go サーバーコード生成
	go tool ogen --target internal/api --clean ../spec/openapi.yaml
