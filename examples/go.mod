module github.com/nsgo-dev/nsgo-stage/examples

go 1.27.4

require (
	github.com/makiuchi-d/gozxing v0.1.1
	github.com/nsgo-dev/nsgo v0.5.1-nightly.20261207.0.20261208103002-6a8ffb5b83bc
	github.com/nsgo-dev/nsgo-stage/audio v0.0.0
	github.com/nsgo-dev/nsgo-stage/motion v0.0.0
)

require (
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/nsgo-dev/nsgo-media v0.1.1-0.20261130123330-114e180a60fa // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/xerrors v0.0.0-20240903120638-7835f813f4da // indirect
)

replace (
	github.com/nsgo-dev/nsgo-stage/audio => ../audio
	github.com/nsgo-dev/nsgo-stage/motion => ../motion
)
