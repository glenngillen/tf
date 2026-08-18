# tf

> **tf — your favourite IaC system, simplified.**

`tf` is an independent, open-source interface for Terraform and OpenTofu. It
preserves the underlying CLI while adding focused, compact plan reviews.
Expandable resource diffs and polished inline apply progress are next on the
roadmap.

Enhanced planning is available now. In an interactive terminal, `tf plan`
consumes the engine's machine-readable event stream and renders refresh work
in place. Successful refresh lines collapse into a summary; changes,
diagnostics, and failures remain in the final output. Non-interactive output
and `--ui=raw` preserve the underlying CLI behavior.

## Design principles

- Unknown commands and arguments remain usable through transparent proxying.
- Destructive and replacement operations receive the strongest visual weight.
- Enhanced output progressively falls back from Nerd Font and truecolor themes
  to Unicode, ASCII, and plain line-oriented output.
- State is never communicated through color or iconography alone.
- `tf` applies the exact saved plan that it presented for approval.

## Development

Build or install the binary before using it from another IaC project. `go run`
is only suitable while the current directory is this repository.

```sh
go build -o ./dist/tf ./cmd/tf
./dist/tf version
go test ./...
```

To make `tf` available from every working directory:

```sh
go install ./cmd/tf
tf version
```

Ensure `$(go env GOPATH)/bin` is in `PATH`. Alternatively, invoke the built
binary by absolute path from the Terraform/OpenTofu configuration directory:

```sh
cd /path/to/infrastructure
/path/to/tf/dist/tf plan
```

Select an execution engine with a leading `tf` option or environment variable:

```sh
tf --engine=tofu plan
TF_ENGINE=tofu tf plan
TF_ICONS=nerd tf plan
tf --ui=raw plan
```

Terraform is a trademark of HashiCorp, Inc. and/or IBM. This project is
independent and is not affiliated with or endorsed by HashiCorp or IBM.

## License

GPL-3.0-only. See [LICENSE](LICENSE).
