# otel

One-call OpenTelemetry bootstrap: OTLP/gRPC traces, metrics and logs, with the
W3C trace-context + baggage propagator, all registered globally.

```go
shutdown, err := otel.SetupOTelSDK(ctx)
if err != nil {
	return err
}
defer shutdown(context.Background())
```

`OTEL_EXPORTER_OTLP_ENDPOINT` is required (`SetupOTelSDK` returns an error
without it); everything else (headers, TLS, protocol knobs, metric export
interval) follows the standard `OTEL_*` environment variables. Traces are
always sampled; sampling is the collector's job.
