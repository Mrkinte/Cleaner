GO      ?= go
APP     := cleaner
BIN     := build/$(APP)
VERSION ?= $(shell bash script/version.sh)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build build-go web dev run fmt vet test clean scan

all: build

# 完整构建：先编前端，再把产物嵌入二进制
build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/cleaner

# 只编后端，复用已有的 web/dist
build-go:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/cleaner

web:
	cd web && npm run build

# 前端热更新 + 后端 API（需另开一个终端跑 make run）
dev:
	cd web && npm run dev

run:
	$(GO) run ./cmd/cleaner serve

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

# 以 root 运行才有完整权限，非 root 会降级
scan: build-go
	./$(BIN) scan

clean:
	rm -rf build
