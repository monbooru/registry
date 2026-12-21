module github.com/monbooru/registry/examples/plugins/simple-rotate-and-crop

go 1.27.5

require (
	github.com/monbooru/registry/sdk/go v0.1.0
	golang.org/x/image v0.48.0
)

replace github.com/monbooru/registry/sdk/go => ../../../sdk/go
