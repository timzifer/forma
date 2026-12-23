# Everything runs locally. The comparisons need Python with uharfbuzz 0.57.0, or
# Docker, and for layouts Node with Playwright. What is missing is skipped.
FUZZTIME ?= 10s
SEED ?= 1
UNICODE := conformance/testdata/unicode

.PHONY: check test wasm fuzz bench conformance oracle generate

check: test wasm conformance ## all that must pass before a merge

test:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./... && go test -race ./...
	cd raster && go vet ./... && go test -race ./...

wasm: ## the library builds for every kind of target
	@for t in js/wasm wasip1/wasm windows/amd64 linux/386 linux/arm64; do \
		echo $$t; \
		GOOS=$${t%/*} GOARCH=$${t#*/} go build ./... && \
		(cd raster && GOOS=$${t%/*} GOARCH=$${t#*/} go build ./...) || exit 1; \
	done

fuzz:
	go test . -run '^$$' -fuzz FuzzLayout -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./segment -run '^$$' -fuzz FuzzBreaks -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./bidi -run '^$$' -fuzz FuzzResolve -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./font -run '^$$' -fuzz FuzzParse -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./font -run '^$$' -fuzz FuzzDamage -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./shaping -run '^$$' -fuzz FuzzText -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./shaping -run '^$$' -fuzz FuzzDamage -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	cd raster && go test . -run '^$$' -fuzz FuzzPaint -fuzztime $(FUZZTIME) -fuzzminimizetime 1x

bench:
	go test ./... -run '^$$' -bench .
	cd raster && go test . -run '^$$' -bench .
	cd conformance && go test . -run '^$$' -bench .

conformance: ## compare with Unicode's tests, HarfBuzz, FreeType and Chromium
	cd conformance && go vet ./... && go test -count=1 . -seed $(SEED)

oracle: ## the container with HarfBuzz, where Python lacks it
	docker build -t forma-oracle:0.57.0 conformance/oracle

generate: ## make the tables again; downloads the Unicode Character Database
	cd internal/ucd && go run ./gen -cache ../../$(UNICODE)
	cd shaping && go run ./gen -cache ../$(UNICODE)
