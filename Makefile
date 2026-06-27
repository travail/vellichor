.PHONY: setup generate lint

setup:    ## 全依存をインストール
	$(MAKE) -C frontend setup
	$(MAKE) -C backend setup

generate: ## 全コード生成
	$(MAKE) -C backend generate
	$(MAKE) -C frontend generate

lint:     ## 全lint
	$(MAKE) -C frontend lint
