FROM node:22-alpine AS web-builder
WORKDIR /build/web
COPY web/ ./
RUN npm install --global "$(node -p 'require("./package.json").packageManager')" \
    && pnpm install --frozen-lockfile \
    && pnpm build

FROM golang:1.22-alpine AS server-builder
WORKDIR /build/server
COPY server/ ./
COPY --from=web-builder /build/server/cmd/xcpc-hub/webdist ./cmd/xcpc-hub/webdist
ENV CGO_ENABLED=0
RUN go build -ldflags="-s -w" -o /out/xcpc-hub ./cmd/xcpc-hub

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata font-noto-cjk
ENV TZ=Asia/Shanghai
WORKDIR /app
COPY --from=server-builder /out/xcpc-hub /app/xcpc-hub
VOLUME ["/data"]
EXPOSE 8080 1123/udp
ENTRYPOINT ["/app/xcpc-hub"]
