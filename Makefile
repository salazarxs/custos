# Compatible con GNU Make 3.81 (el de macOS): sin funciones ni sintaxis de Make 4.

.PHONY: dev dev-api dev-web web-build build test test-install lint docker

# Desarrollo: la API en :8420 y Vite en :5173 (que le reenvía /api).
dev:
	$(MAKE) -j2 dev-api dev-web

dev-api:
	VIGIA_DATA_DIR=./data go run ./cmd/vigia

dev-web:
	pnpm --dir web dev

# Compila la SPA y la copia a internal/webui/dist para embeberla.
# El glob no toca .gitkeep, que mantiene la carpeta en git.
web-build:
	pnpm --dir web install --frozen-lockfile
	pnpm --dir web build
	rm -rf internal/webui/dist/*
	cp -R web/dist/. internal/webui/dist/

build: web-build
	go build -trimpath -ldflags="-s -w" -o bin/vigia ./cmd/vigia

test: test-install
	go test ./... -race
	pnpm --dir web test

# Pruebas del instalador con comandos falsos (no toca el sistema).
test-install:
	bash scripts/test-install.sh

lint:
	go vet ./...
	pnpm --dir web exec tsc --noEmit
	bash -n install.sh
	bash -n scripts/test-install.sh

docker:
	docker build -t vigia:dev .
