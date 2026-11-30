# XCPC-Hub Monorepo Build & Verification Makefile

.PHONY: all server web launcher test-server test-printer build-single-binary

all: build-single-binary

ifeq ($(OS),Windows_NT)
EXEEXT := .exe
endif

server test-server: export CGO_ENABLED := 0

server: web
	cd server && go build -o ../bin/xcpc-hub$(EXEEXT) ./cmd/xcpc-hub

web:
	cd web && pnpm install --frozen-lockfile
	cd web && pnpm build

build-single-binary: server

launcher:
	cd clients/launcher && cargo build --release --target x86_64-pc-windows-gnu

test-server:
	cd server && go test -v ./...

test-printer:
	cd clients/balloon-printer && python -m unittest discover -s tests -v
