# Contributing to zapfx

## Requirements

Use Go 1.26.0 or later for the root module. The integration module and [quick start](README.md#quick-start) require Go 1.27.0 or later. See the [CI workflow](.github/workflows/ci.yml) for the Go and Staticcheck versions used in CI.

## Development

Run commands from the repository root. Format changed Go files with `gofmt` and check the module before submitting a change.

```sh
go mod tidy -diff
go vet ./...
staticcheck ./...
```

## Tests

```sh
go test -count=1 -race -cover ./...
```

For a focused run of the executable documentation, use `go test -v -run '^Example' .`.

## Integration tests

The root test command skips the separate module in [tests/integration](tests/integration). Its relative `replace` points to the local zapfx checkout. Run these checks separately to exercise confx configuration and the Fx process lifecycle.

```sh
(
    cd tests/integration
    go mod tidy -diff
    go vet ./...
    staticcheck ./...
    go test -count=1 -race ./...
)
```

## Benchmarks

Run the full suite or select the buffer benchmarks. Compare changes on the same machine with the same Go version and CPU settings. Keep benchmark names stable across revisions.

```sh
go test -run '^$' -bench . -benchmem ./...
go test -run '^$' -bench '^BenchmarkBuffer$' -benchmem .
```

## Documentation

Update GoDoc and the [README](README.md) when the public contract changes. Keep runnable examples in sync with the documented behavior. Update the matching `.scenarios` files under [tests](tests) when adding or changing test cases.

## Pull requests

Keep each pull request focused. Describe any public API or behavior changes and include a regression test for a bug fix. Preserve each module's minimum Go version and keep machine-specific paths out of module files.
