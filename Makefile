# XCPC-Hub Monorepo Build & Verification Makefile

.PHONY: all server web launcher test-server test-printer build-single-binary

all: web build-single-binary

server:
	cd server && set CGO_ENABLED=0&& go build -o ../bin/xcpc-hub.exe ./cmd/xcpc-hub

web:
	cd web && pnpm install && pnpm -r build

build-single-binary: web server

launcher:
	cd clients/launcher && cargo build --release --target x86_64-pc-windows-gnu

test-server:
	cd server && set CGO_ENABLED=0&& go test -v ./...

test-printer:
	cd clients/balloon-printer && python -m unittest discover -s tests -v
