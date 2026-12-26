module github.com/nsgo-dev/nsgo-stage/motion

go 1.27.5

require (
	github.com/nsgo-dev/nsgo v0.7.1-nightly.20261226.0.20261226075003-6c911f0404a5
	github.com/nsgo-dev/nsgo-media v0.2.1-0.20261225141412-4f6b20dd6638
	github.com/nsgo-dev/nsgo-stage/audio v0.0.0-20261225135351-67de7c154c51
)

require (
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/makiuchi-d/gozxing v0.1.1 // indirect
	golang.org/x/image v0.49.0 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/xerrors v0.0.0-20240903120638-7835f813f4da // indirect
)

replace github.com/nsgo-dev/nsgo-stage/audio => ../audio
