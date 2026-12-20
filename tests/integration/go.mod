module github.com/uchaloop/zapfx/tests/integration

go 1.27.0

require (
	github.com/uchaloop/confmaker/v3 v3.1.0
	github.com/uchaloop/confx v0.10.0
	github.com/uchaloop/zapfx v0.0.0
	go.uber.org/fx v1.24.0
	go.uber.org/zap v1.28.0
)

require (
	github.com/uchaloop/validate v1.0.0 // indirect
	go.uber.org/dig v1.19.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
)

replace github.com/uchaloop/zapfx => ../..
