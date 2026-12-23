module github.com/timzifer/forma/conformance

go 1.27

require (
	github.com/andybalholm/brotli v1.3.0
	github.com/go-text/typesetting v0.3.5
	github.com/go-text/typesetting-utils v0.0.0-20260419141703-4ffe8874dabc
	github.com/gogpu/wgpu v0.34.14
	github.com/timzifer/forma v0.1.0
	github.com/timzifer/forma/fonts v0.0.0
	github.com/timzifer/forma/fonts/cjk v0.0.0
	github.com/timzifer/forma/raster v0.0.0
	github.com/timzifer/forma/ximage v0.0.0-00010101000000-000000000000
	github.com/timzifer/stilus v0.20.0
	github.com/timzifer/stilus/gpu v0.8.2
	golang.org/x/image v0.49.0
)

require (
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.5.5 // indirect
	github.com/gogpu/gpucontext v0.32.0 // indirect
	github.com/gogpu/gputypes v0.8.2 // indirect
	github.com/gogpu/naga v0.21.10 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

replace github.com/timzifer/forma => ../

replace github.com/timzifer/forma/raster => ../raster

replace github.com/timzifer/forma/ximage => ../ximage

replace github.com/timzifer/forma/fonts => ../fonts

replace github.com/timzifer/forma/fonts/cjk => ../fonts/cjk
