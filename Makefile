BIN      := qsql
VERSION  ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)
TARGETS  := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64

.PHONY: build test test-integration dist clean

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/$(BIN) .

test:
	go test ./...

# Needs a Postgres, e.g.:
#   docker run --rm -d --name qsql-pg -e POSTGRES_PASSWORD=pw -p 5432:5432 postgres:17
test-integration:
	QSQL_TEST_DSN=$${QSQL_TEST_DSN:-postgres://postgres:pw@localhost:5432/postgres?sslmode=disable} go test -count=1 ./internal/db/postgres/

dist:
	@for t in $(TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "building $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags "$(LDFLAGS)" -o dist/$(BIN)-$$os-$$arch$$ext . || exit 1; \
	done

clean:
	rm -rf bin dist
