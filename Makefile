GO ?= go
DOCKER ?= docker
VERSION ?= dev
IMAGE ?= crestload:$(VERSION)
LDFLAGS := -s -w -X crestload/internal/version.Version=$(VERSION)
OUT := dist

.PHONY: all build test race vet fmt check cross clean examples serve harness coverage docker docker-up docker-down

NODE ?= node
HARNESS ?= node scripts/harness/check-all.mjs

all: build

build:
	mkdir -p $(OUT)
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT)/crestload ./cmd/crestload
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT)/mockapi ./examples/mockapi

test:
	$(GO) test -count=1 ./...

race:
	CGO_ENABLED=1 $(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal examples

harness:
	$(HARNESS)

coverage:
	$(GO) test -count=1 -coverprofile=coverage.out ./...

check:
	@test -z "$$(gofmt -l cmd internal examples)" || (echo "gofmt failed"; gofmt -l cmd internal examples; exit 1)
	$(GO) vet ./...
	$(GO) test -count=1 ./...
	$(GO) build ./...
	mkdir -p $(OUT)
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -o $(OUT)/crestload-linux-amd64 ./cmd/crestload

cross:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT)/crestload-linux-amd64 ./cmd/crestload
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT)/mockapi-linux-amd64 ./examples/mockapi
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT)/crestload-linux-arm64 ./cmd/crestload
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT)/crestload-darwin-amd64 ./cmd/crestload
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(OUT)/crestload-darwin-arm64 ./cmd/crestload

examples:
	mkdir -p $(OUT)
	$(GO) build -o $(OUT)/mockapi ./examples/mockapi

serve: build
	$(OUT)/crestload serve

# 容器镜像：源码构建（需要能拉取 golang/alpine 与 Go 模块）。
docker:
	$(DOCKER) build --build-arg VERSION=$(VERSION) -t $(IMAGE) .

# 容器镜像：复用 cross 产物，服务器不装 Go 工具链也能构建。
docker-prebuilt: cross
	$(DOCKER) build -f Dockerfile.prebuilt --build-arg VERSION=$(VERSION) -t $(IMAGE) .

docker-up:
	$(DOCKER) compose up -d --build

docker-down:
	$(DOCKER) compose down

clean:
	rm -rf $(OUT) data coverage.out coverage.html