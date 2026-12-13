COUNT := $(shell git rev-list --count HEAD 2>/dev/null)
HASH  := $(shell git rev-parse --short=6 HEAD 2>/dev/null)

# Without git history, the defaults in main.go apply (0.0-dev).
ifneq ($(HASH),)
LDFLAGS := -X main.commitCount=$(COUNT) -X main.commitHash=$(HASH)
endif

.PHONY: build install test

build:
	go build -ldflags "$(LDFLAGS)" -o punch .

install:
	go install -ldflags "$(LDFLAGS)" .

test:
	go test ./...