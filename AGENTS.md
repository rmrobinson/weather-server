# AGENTS.md

Go service that ingests Ecowitt WS90/GW2000 data over MQTT, stores it in InfluxDB v2, and serves it via gRPC, HTTP/SSE, and a dashboard. See `README.md` for setup, config, and API details.

## Layout

- `cmd/weather/` — `weatherd` entrypoint
- `internal/` — `ingester` (MQTT, validation), `store` (InfluxDB + Flux tasks), `hub` (live fan-out), `api` (HTTP), `grpcserver`, `dashboard`, `solar`, `config`, `types`
- `proto/weather/` — gRPC definitions
- `deploy/` — systemd installer and Docker files

## Commands

```bash
go build ./...
go test ./...
go run ./cmd/weather/ --config ./config.yaml
```

## Notes

- Secrets (`INFLUX_TOKEN`, `WEATHER_PSK`) come from environment variables, never `config.yaml`. `config.yaml` is gitignored; edit `config.yaml.example` for new options.
- The binary/unit is `weatherd` but the command lives in `cmd/weather`.
