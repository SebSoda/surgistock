GO ?= go
NODE ?= node

.PHONY: run build test vet check tidy clean

run:
	$(GO) run ./cmd/server

build:
	$(GO) build -o bin/surgistock.exe ./cmd/server
	$(GO) build -o bin/importlegacy.exe ./cmd/importlegacy

test:
	$(GO) test -count=1 ./...

vet:
	$(GO) vet ./...

# Verificación completa antes de dar una fase por terminada.
check: build vet test
	$(NODE) --check internal/web/static/app.js
	$(NODE) --check internal/web/static/theme.js

tidy:
	$(GO) mod tidy

# Solo artefactos de compilación. Nunca borra data/: puede contener la base.
clean:
	-rm -rf bin
