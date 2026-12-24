# Everything runs locally. The comparisons need Python with uharfbuzz 0.57.0, or
# Docker, fontTools with brotli, FreeType, and Node with the Chromium of
# Playwright 1.63.0; make stage gets what of it is missing. make conformance
# skips what is not there, make offline does not. GPU=hardware compares with a
# GPU instead of the software adapter of wgpu.
FUZZTIME ?= 10s
SEED ?= 1
ROUNDS ?= 25
GPU ?= software
UNICODE := conformance/testdata/unicode

.PHONY: check test wasm fuzz bench speed conformance stage offline oracle generate

check: test wasm conformance ## all that must pass before a merge

test:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./... && go test -race ./...
	cd raster && go vet ./... && go test -race ./...
	cd ximage && go vet ./... && go test -race ./...
	cd fonts && go vet ./... && cd cjk && go vet ./...

wasm: ## the library builds for every kind of target
	@for t in js/wasm wasip1/wasm windows/amd64 linux/386 linux/arm64; do \
		echo $$t; \
		GOOS=$${t%/*} GOARCH=$${t#*/} go build ./... && \
		(cd raster && GOOS=$${t%/*} GOARCH=$${t#*/} go build ./...) && \
		(cd ximage && GOOS=$${t%/*} GOARCH=$${t#*/} go build ./...) || exit 1; \
	done

fuzz:
	go test . -run '^$$' -fuzz FuzzLayout -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./segment -run '^$$' -fuzz FuzzBreaks -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./words -run '^$$' -fuzz FuzzWords -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./words -run '^$$' -fuzz FuzzDictionary -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./bidi -run '^$$' -fuzz FuzzResolve -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./font -run '^$$' -fuzz FuzzParse -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./font -run '^$$' -fuzz FuzzDamage -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./shaping -run '^$$' -fuzz FuzzText -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./shaping -run '^$$' -fuzz FuzzDamage -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./font -run '^$$' -fuzz FuzzCFF -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./font -run '^$$' -fuzz FuzzType1 -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./font -run '^$$' -fuzz FuzzSubset -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./system -run '^$$' -fuzz FuzzFaces -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./woff -run '^$$' -fuzz FuzzDecode -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./woff -run '^$$' -fuzz FuzzTransform -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./woff -run '^$$' -fuzz FuzzLeftEdges -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	go test ./internal/brotli -run '^$$' -fuzz FuzzDecode -fuzztime $(FUZZTIME) -fuzzminimizetime 1x
	cd raster && go test . -run '^$$' -fuzz FuzzPaint -fuzztime $(FUZZTIME) -fuzzminimizetime 1x

bench:
	go test ./... -run '^$$' -bench .
	cd raster && go test . -run '^$$' -bench .
	cd conformance && go test . -run '^$$' -bench .

speed: ## measure shaping by forma, HarfBuzz and go-text, one after the other
	cd conformance && go test . -count=1 -v -run '^TestSpeed$$' -rounds $(ROUNDS)

conformance: ## compare with Unicode's tests, HarfBuzz, FreeType and Chromium
	cd conformance && go vet ./... && FORMA_GPU=$(GPU) go test -count=1 . -seed $(SEED)

stage: ## get what the comparisons need, to run them later without a network
	cd conformance && go mod download
	@python3 -c 'import uharfbuzz; assert uharfbuzz.__version__ == "0.57.0"' 2>/dev/null || \
		docker image inspect forma-oracle:0.57.0 >/dev/null 2>&1 || \
		pip install uharfbuzz==0.57.0
	@python3 -c 'import brotli, fontTools, freetype; assert (fontTools.version, brotli.__version__, freetype.version()) == ("4.69.1", "1.2.1", (2, 13, 2))' 2>/dev/null || \
		pip install fonttools==4.69.1 brotli==1.2.1 freetype-py==2.5.1
	@cd conformance/oracle && node version.js check >/dev/null 2>&1 || \
		{ npm ci && npx playwright install chromium && node version.js check; }
	cd conformance && go test -count=1 -v -run TestFixtures .

offline: ## conformance without a network; what is missing or of another version fails
	cd conformance && GOPROXY=off FORMA_STRICT=1 FORMA_GPU=$(GPU) go test -count=1 . -seed $(SEED)

oracle: ## the container with HarfBuzz, where Python lacks it
	docker build -t forma-oracle:0.57.0 conformance/oracle

generate: ## make the tables again; downloads the Unicode Character Database
	cd internal/ucd && go run ./gen -cache ../../$(UNICODE)
	cd shaping && go run ./gen -cache ../$(UNICODE)
