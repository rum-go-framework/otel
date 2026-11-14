package otel

import (
	"context"
	"testing"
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
