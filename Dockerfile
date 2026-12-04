# crestload 容器镜像：多阶段构建，运行镜像不含 Go 工具链。
#
#   docker build -t crestload:dev .
#   docker compose up -d
#
# 构建参数：
#   VERSION        写入二进制的版本号（默认 dev）
#   GO_IMAGE       构建阶段基础镜像（默认 golang:1.27.4-alpine，与 go.mod 的 go 指令一致）
#   RUNTIME_IMAGE  运行阶段基础镜像（默认 alpine:3.22）
#   GOPROXY        Go 模块代理（默认官方；国内可传 https://goproxy.cn,direct）
#
# 运行镜像约定：
#   /data   数据目录（脚本、运行记录、报告），建议挂载卷
#   8089    Web UI/API 端口
#   容器以 root 启动入口脚本，修正数据目录属主后降权到 crestload(10001) 运行。

ARG GO_IMAGE=golang:1.27.4-alpine
ARG RUNTIME_IMAGE=alpine:3.22

FROM ${GO_IMAGE} AS build
ARG VERSION=dev
ARG GOPROXY=https://proxy.golang.org,direct
ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=local \
    GOOS=linux \
    GOPROXY=${GOPROXY}
WORKDIR /src
# 先只拷贝依赖清单，命中 Docker 层缓存后修改源码不需要重新下载模块。
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -buildvcs=false \
      -ldflags "-s -w -X crestload/internal/version.Version=${VERSION}" \
      -o /out/crestload ./cmd/crestload

FROM ${RUNTIME_IMAGE} AS runtime
ARG VERSION=dev
LABEL org.opencontainers.image.title="Crestload" \
      org.opencontainers.image.description="Go load generator with embedded web UI" \
      org.opencontainers.image.version="${VERSION}"
# ca-certificates: HTTPS 目标与 HTTPS 代理；tzdata: 报告时间展示；su-exec: 入口降权。
RUN apk add --no-cache ca-certificates tzdata su-exec \
 && addgroup -S -g 10001 crestload \
 && adduser -S -D -H -u 10001 -G crestload -h /data crestload \
 && mkdir -p /data \
 && chown crestload:crestload /data
COPY --from=build /out/crestload /usr/local/bin/crestload
COPY deploy/docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod 0755 /usr/local/bin/crestload /usr/local/bin/docker-entrypoint.sh
EXPOSE 8089
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8089/api/v1/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["serve", "--listen", "0.0.0.0:8089", "--allow-remote", "--data-dir", "/data"]
