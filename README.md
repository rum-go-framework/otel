# otel

`otel` configures process-wide OpenTelemetry traces, metrics, and logs over
OTLP/gRPC. Use it at application startup when the application owns telemetry
configuration.

Libraries should use the OpenTelemetry APIs and leave provider setup to the
application.

## Install

Install the module with `go get`.

```sh
go get github.com/rum-go-framework/otel
```

## Usage

With a local collector listening for plaintext OTLP/gRPC on port `4317`, save
this as `main.go` and run it with the path to a file.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	bootstrap "github.com/rum-go-framework/otel"
	"go.opentelemetry.io/otel"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: fileinfo <file>")
	}
	if err := run(context.Background(), os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, path string) (err error) {
	shutdown, err := bootstrap.SetupOTelSDK(ctx)
	if err != nil {
		return fmt.Errorf("set up telemetry: %w", err)
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(
			context.Background(), 10*time.Second,
		)
		defer cancel()
		if shutdownErr := shutdown(flushCtx); shutdownErr != nil {
			err = errors.Join(
				err,
				fmt.Errorf(
					"shut down telemetry: %w", shutdownErr,
				),
			)
		}
	}()

	_, span := otel.Tracer("fileinfo").Start(ctx, "stat file")
	defer span.End()
	info, err := os.Stat(path)
	if err != nil {
		span.RecordError(err)
		return err
	}
	fmt.Printf("%d bytes\n", info.Size())
	return nil
}
```

Run the example with the collector endpoint and service name set.

```sh
OTEL_SERVICE_NAME=fileinfo \
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317 \
  go run . report.txt
```

## Configuration

### Endpoints

`OTEL_EXPORTER_OTLP_ENDPOINT` must be nonempty even if all three signal-specific
endpoints are set. These variables override the shared endpoint for their
respective signals.

- Traces use `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`.
- Metrics use `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`.
- Logs use `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`.

Use `https://` for TLS and `http://` for plaintext gRPC. The gRPC exporters also
read standard OTLP metadata and TLS settings, such as
`OTEL_EXPORTER_OTLP_HEADERS` and `OTEL_EXPORTER_OTLP_CERTIFICATE`.

### Service name

`OTEL_SERVICE_NAME` sets the service name on the default resource shared by all
three providers.

### Traces

Traces use `AlwaysSample()` and are exported in batches. `OTEL_TRACES_SAMPLER`
has no effect on this provider. Configure sampling in the collector if needed.

### Metrics

Metrics are collected and exported every 60 seconds by default. The reader
timeout defaults to 30 seconds.

`OTEL_METRIC_EXPORT_INTERVAL` and `OTEL_METRIC_EXPORT_TIMEOUT` are in
milliseconds.

### Logs

Logs use the SDK batch processor.

## API

### SetupOTelSDK

Call `SetupOTelSDK` to initialize the SDK exporters.

```go
func SetupOTelSDK(ctx context.Context) (
	shutdown func(context.Context) error,
	err error,
)
```

Setup installs the global tracer, meter, and logger providers and a composite
W3C Trace Context and Baggage propagator.

Use `otel.Tracer` and `otel.Meter` from `go.opentelemetry.io/otel` for traces
and metrics, and `global.Logger` from `go.opentelemetry.io/otel/log/global` for
logs.

Existing standard library log output requires a separate bridge to reach OTLP.

## Errors

Check the setup error before using `shutdown`. An unset or empty shared
endpoint returns an error and a nil function.

If exporter initialization fails, setup attempts to clean up providers it
already created and joins cleanup errors with the setup error. Global
registrations are installed only after every provider is created, so they stay
untouched on failure.

Exporters connect asynchronously, so setup can succeed even if the collector
is unreachable.

## Lifecycle

Call `shutdown` after application work has stopped and spans have ended. It
attempts to flush and stop all three providers and returns their joined errors.

It is safe to call concurrently and repeatedly. Cleanup runs once and every
call returns the same error. Shutdown leaves the global registrations in place.

## Anti-patterns

### Calling SetupOTelSDK per request or from multiple components

Set it up once before starting workers because setup replaces process-wide
providers.

### Setting the OTLP protocol to use an OTLP/HTTP receiver

Point the exporters at an OTLP/gRPC receiver. The transport is fixed even when
you set `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf` or the endpoint URL starts
with `http://`.

### Reusing a canceled request or signal context for shutdown

Create a fresh context with a timeout at shutdown so the providers have time
to flush.
