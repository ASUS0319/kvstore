BIN := kv
GO  ?= go

.PHONY: all build test bench crash clean

all: build

build: ; $(GO) build -o $(BIN) ./cmd/kv

test: ; $(GO) test ./... -v

bench: build ; ./$(BIN) bench -n 20000 -sync=false && ./$(BIN) bench -n 20000 -sync=true

crash: build ; ./crash_test.sh

clean: ; rm -f $(BIN) kv.exe; rm -rf data
