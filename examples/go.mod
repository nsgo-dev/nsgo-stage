module github.com/nsgo-dev/nsgo-stage/examples

go 1.27.4

require (
	github.com/nsgo-dev/nsgo v0.4.1-nightly.20261202.0.20261203103300-8f15dc9e786e
	github.com/nsgo-dev/nsgo-stage/motion v0.0.0
	github.com/nsgo-dev/nsgo-stage/audio v0.0.0
)

require (
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/makiuchi-d/gozxing v0.1.1 // indirect
	github.com/nsgo-dev/nsgo-media v0.1.1-0.20261130123330-114e180a60fa // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/xerrors v0.0.0-20240903120638-7835f813f4da // indirect
)

replace (
	github.com/nsgo-dev/nsgo-stage/motion => ../motion
	github.com/nsgo-dev/nsgo-stage/audio => ../audio
)
