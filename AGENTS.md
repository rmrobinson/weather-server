# AGENTS.md

Go service that ingests Ecowitt WS90/GW2000 data over MQTT, stores it in InfluxDB v2, and serves it via gRPC, HTTP/SSE, and a dashboard. See `README.md` for setup, config, and API details.

## Layout

- `cmd/weather/` — `weatherd` entrypoint
- `internal/` — `ingester` (MQTT, validation), `store` (InfluxDB + Flux tasks), `hub` (live fan-out), `api` (HTTP), `grpcserver`, `dashboard`, `solar`, `config`, `types`
- `proto/weather/` — gRPC definitions
- `deploy/` — systemd installer and Docker files

## Commands

```bash
make build   # builds ./weatherd
make test    # go test -race ./...
make lint    # golangci-lint (config in .golangci.yml)
make fmt     # apply gofmt
make check   # everything CI runs, including govulncheck
go run ./cmd/weather/ --config ./config.yaml
```

## Git and Pull Requests

- Work on a branch and merge through a GitHub pull request. `main` is protected: PRs are squash-merged only, the branch must be up to date, and the `CI` check must pass.
- The PR title and body become the commit message on `main`. Keep subjects short, imperative, and capitalized.
- Ask for explicit approval before running `git commit`.
- Never commit agent memory or local agent config (`memory/`, `MEMORY.md`, `.claude/`, `CLAUDE.local.md`) or `.env` files. They are gitignored, and CI fails if any are tracked. Durable project knowledge belongs in this file or `docs/`.
- `AGENTS.md` is the source of truth for agent guidance; `CLAUDE.md` only imports it.

## Notes

- Secrets (`INFLUX_TOKEN`, `WEATHER_PSK`) come from environment variables, never `config.yaml`. `config.yaml` is gitignored; edit `config.yaml.example` for new options.
- The binary/unit is `weatherd` but the command lives in `cmd/weather`.
