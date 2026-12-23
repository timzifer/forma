module github.com/timzifer/forma/conformance

go 1.27

require (
	github.com/andybalholm/brotli v1.3.0
	github.com/go-text/typesetting v0.3.5
	github.com/go-text/typesetting-utils v0.0.0-20260419141703-4ffe8874dabc
	github.com/timzifer/forma v0.0.0
	github.com/timzifer/forma/fonts v0.0.0
	github.com/timzifer/forma/fonts/cjk v0.0.0
	github.com/timzifer/forma/raster v0.0.0
	github.com/timzifer/stilus v0.20.0
	golang.org/x/image v0.23.0
)

replace github.com/timzifer/forma => ../

replace github.com/timzifer/forma/raster => ../raster

replace github.com/timzifer/forma/fonts => ../fonts

replace github.com/timzifer/forma/fonts/cjk => ../fonts/cjk
