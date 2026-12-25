.PHONY: tools build test up down sql verify

## tools: install the pinned ClickHouse and Prometheus into bin/
tools:
	scripts/get-clickhouse.sh
	scripts/get-prometheus.sh

## build: build quest into bin/, and the Java programs (this also downloads
## what they need, so the first quest starts fast)
build:
	go build -o bin/quest ./cmd/quest
	./gradlew --quiet installDist

## test: unit tests of the tools and the Java library
test:
	go vet ./...
	go test ./...
	./gradlew --quiet test

## up, down, sql: the lab's ClickHouse server
up down sql:
	bin/quest $@

## verify: prove that a level is fair, e.g. make verify LEVEL=L2-insert-night JOBS=2
verify: build
	JOBS=$(or $(JOBS),1) scripts/verify-level.sh $(LEVEL)
