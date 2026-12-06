package otel

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	otel_log "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/trace"
)

// SetupOTelSDK bootstraps the OpenTelemetry pipeline (traces, metrics and logs
// over OTLP/gRPC) and registers the providers and propagator globally.
// It requires OTEL_EXPORTER_OTLP_ENDPOINT; the exporters read the rest of
// their configuration from the standard OTEL_* environment variables.
// If it does not return an error, make sure to call shutdown for proper cleanup.
func SetupOTelSDK(ctx context.Context) (shutdown func(context.Context) error, err error) {
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		return nil, errors.New("OTEL_EXPORTER_OTLP_ENDPOINT environment variable is not set")
	}

	var (
		shutdownFuncs []func(context.Context) error
		once          sync.Once
		shutdownErr   error
	)

	// shutdown is safe for concurrent and repeated calls: cleanup runs once and
	// every caller gets the same joined error.
	shutdown = func(ctx context.Context) error {
		once.Do(func() {
			for _, fn := range shutdownFuncs {
				shutdownErr = errors.Join(shutdownErr, fn(ctx))
			}
		})
		return shutdownErr
	}

	// handleErr calls shutdown for cleanup and makes sure that all errors are returned.
	// The setup ctx may be expired or canceled (that can be why setup failed),
	// so rollback gets a fresh bounded one.
	handleErr := func(inErr error) {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		err = errors.Join(inErr, shutdown(rollbackCtx))
	}

	tracerProvider, err := newTracerProviderFn(ctx)
	if err != nil {
		handleErr(err)
		return
	}
	shutdownFuncs = append(shutdownFuncs, tracerProvider.Shutdown)

	meterProvider, err := newMeterProvider(ctx)
	if err != nil {
		handleErr(err)
		return
	}
	shutdownFuncs = append(shutdownFuncs, meterProvider.Shutdown)

	loggerProvider, err := newLoggerProviderFn(ctx)
	if err != nil {
		handleErr(err)
		return
	}
	shutdownFuncs = append(shutdownFuncs, loggerProvider.Shutdown)

	// Globals are installed only after every component exists, so a failed
	// setup never leaves them pointing at providers it already shut down.
	otel.SetTextMapPropagator(newPropagator())
	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)
	global.SetLoggerProvider(loggerProvider)
	return
}

// Test seams: they let tests make a later component fail after earlier ones
// were created.
var (
	newTracerProviderFn = newTracerProvider
	newLoggerProviderFn = newLoggerProvider
)

func newPropagator() propagation.TextMapPropagator {
	return propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	)
}

func newTracerProvider(ctx context.Context) (*trace.TracerProvider, error) {
	traceExporter, err := otlptracegrpc.New(ctx)
	if err != nil {
		return nil, err
	}

	return trace.NewTracerProvider(
		trace.WithSampler(trace.AlwaysSample()),
		trace.WithBatcher(traceExporter),
	), nil
}

func newMeterProvider(ctx context.Context) (*metric.MeterProvider, error) {
	metricExporter, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return nil, err
	}

	return metric.NewMeterProvider(
		metric.WithReader(metric.NewPeriodicReader(metricExporter)),
	), nil
}

func newLoggerProvider(ctx context.Context) (*otel_log.LoggerProvider, error) {
	logExporter, err := otlploggrpc.New(ctx)
	if err != nil {
		return nil, err
	}

	return otel_log.NewLoggerProvider(
		otel_log.WithProcessor(otel_log.NewBatchProcessor(logExporter)),
	), nil
}
