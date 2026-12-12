module github.com/nsgo-dev/nsgo-stage/examples

go 1.27.5

require (
	github.com/makiuchi-d/gozxing v0.1.1
	github.com/nsgo-dev/nsgo v0.6.0
	github.com/nsgo-dev/nsgo-stage/audio v0.0.0
	github.com/nsgo-dev/nsgo-stage/motion v0.0.0
	github.com/nsgo-dev/nsgo-stage/stage3d v0.0.0
)

require (
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/danieljoos/wincred v1.2.3 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/hpinc/go3mf v0.24.2 // indirect
	github.com/hschendel/stl v1.0.5 // indirect
	github.com/nsgo-dev/game v0.5.4-0.20261211221546-8d768db0bd8d // indirect
	github.com/nsgo-dev/kiln-app/apps/kiln v0.0.0-20261212042134-4d31c60fbc9e // indirect
	github.com/nsgo-dev/nsgo-media v0.1.1-0.20261130123330-114e180a60fa // indirect
	github.com/qmuntal/opc v0.7.10 // indirect
	github.com/udhos/gwob v1.1.0 // indirect
	github.com/zalando/go-keyring v0.2.8 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/xerrors v0.0.0-20240903120638-7835f813f4da // indirect
)

replace (
	github.com/nsgo-dev/nsgo-stage/audio => ../audio
	github.com/nsgo-dev/nsgo-stage/motion => ../motion
	github.com/nsgo-dev/nsgo-stage/stage3d => ../stage3d
)
