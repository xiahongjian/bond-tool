# bond-tool 构建与打包入口。
# 全部打包逻辑在 scripts/release.sh，这里只做参数转发。

SHELL := /bin/bash

GO      ?= go
BIN     ?= bond-tool
DIST    ?= dist
GOOS    ?= linux
GOARCH  ?= amd64
VERSION ?=

.DEFAULT_GOAL := help
.PHONY: help build test vet fmt fmt-check check release release-dry clean

help:
	@echo "bond-tool 构建命令"
	@echo ""
	@echo "  make build        本机编译到 dist/bond-tool（源码默认版本）"
	@echo "  make test         运行全部测试"
	@echo "  make vet          go vet 静态检查"
	@echo "  make fmt          gofmt 格式化"
	@echo "  make check        gofmt 校验 + vet + test"
	@echo "  make release      打包发布件（版本取自 git tag）"
	@echo "  make release-dry  只打印打包计划，不写任何文件"
	@echo "  make clean        删除 dist/"
	@echo ""
	@echo "可覆盖变量：VERSION=v2.1.0 DIST=dist GOOS=linux GOARCH=amd64"

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o $(DIST)/$(BIN) .

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w .

fmt-check:
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then \
		echo "以下文件未格式化，请执行 make fmt"; \
		echo "$$out"; \
		exit 1; \
	fi

check: fmt-check vet test

release:
	@bash scripts/release.sh $(if $(VERSION),--version $(VERSION),) --out $(DIST)

release-dry:
	@bash scripts/release.sh --dry-run $(if $(VERSION),--version $(VERSION),) --out $(DIST)

clean:
	rm -rf $(DIST)
