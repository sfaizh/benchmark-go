# benchmark-go
A tool to benchmark query latency for prometheus and loki.

## What it does

- Benchmarks query latency against Prometheus and Loki
- Generates synthetic logs and metrics
- Exposes Prometheus metrics on `/metrics`
- Runs via an interactive terminal menu

## How to run

Spin up containers

```bash
docker compose up --build -d
```

Run the binary

```bash
docker exec -it benchmark-app sh
./benchmark
```

## Metrics

Metrics are exposed at:

```
http://localhost:2112/metrics
```

Prometheus is configured to scrape this endpoint.

## Logs

Logs are written to:

```
/var/log/app.log
```

This path is volume-mounted to `./logs` on the host.

## Interface

- **Run benchmark**  
  Executes the configured Prometheus and Loki queries and prints p50 / p90 / p99 latency.

- **Update query load**  
  Sets how many total queries will be executed per backend.

- **Update workers**  
  Sets the number of concurrent workers issuing queries.

- **Generate logs**  
  Writes synthetic log entries to `/var/log/app.log` where every 10th log is an `ERROR`, the rest are `INFO` with a generated `reqID`.

- **Generate metrics**  
  Emits synthetic Prometheus histogram samples https://prometheus.io/docs/concepts/metric_types/.

## Notes
- We also use `loki_request_duration_seconds_bucket` to get the request latency distribution