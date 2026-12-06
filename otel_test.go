package otel

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/trace"
)

func TestSetupOTelSDKRequiresEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")

	shutdown, err := SetupOTelSDK(context.Background())
	if err == nil {
		t.Fatal("expected error when OTEL_EXPORTER_OTLP_ENDPOINT is unset")
	}
	if shutdown != nil {
		t.Error("shutdown must be nil on error")
	}
}

func TestPartialSetupFailureKeepsGlobalsAndShutsDownCreated(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4317")
	var created *trace.TracerProvider
	oldTracer, oldLogger := newTracerProviderFn, newLoggerProviderFn
	t.Cleanup(func() { newTracerProviderFn, newLoggerProviderFn = oldTracer, oldLogger })
	newTracerProviderFn = func(ctx context.Context) (*trace.TracerProvider, error) {
		tp, err := oldTracer(ctx)
		created = tp
		return tp, err
	}
	errBoom := errors.New("boom")
	newLoggerProviderFn = func(context.Context) (*sdklog.LoggerProvider, error) { return nil, errBoom }
	before := otel.GetTracerProvider()

	// A canceled setup context must not break rollback.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := SetupOTelSDK(ctx)
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if got := otel.GetTracerProvider(); got != before {
		t.Fatalf("global tracer provider replaced: %T", got)
	}
	_, span := created.Tracer("t").Start(context.Background(), "s")
	if span.IsRecording() {
		t.Fatal("created tracer provider was not shut down")
	}
}

func TestShutdownRunsCleanupOnceAndSharesError(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4317")
	sentinel := errors.New("cleanup failed")
	var calls atomic.Int32
	oldLogger := newLoggerProviderFn
	t.Cleanup(func() { newLoggerProviderFn = oldLogger })
	newLoggerProviderFn = func(context.Context) (*sdklog.LoggerProvider, error) {
		return sdklog.NewLoggerProvider(sdklog.WithProcessor(failingProcessor{calls: &calls, err: sentinel})), nil
	}

	shutdown, err := SetupOTelSDK(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = shutdown(ctx)
		}()
	}
	wg.Wait()
	for _, e := range errs {
		if !errors.Is(e, sentinel) {
			t.Fatalf("shutdown error = %v, want sentinel", e)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("cleanup ran %d times, want 1", got)
	}
}

type failingProcessor struct {
	calls *atomic.Int32
	err   error
}

func (failingProcessor) OnEmit(context.Context, *sdklog.Record) error           { return nil }
func (failingProcessor) Enabled(context.Context, sdklog.EnabledParameters) bool { return false }
func (p failingProcessor) Shutdown(context.Context) error                       { p.calls.Add(1); return p.err }
func (failingProcessor) ForceFlush(context.Context) error                       { return nil }
