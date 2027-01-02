// Package telemetry configura OpenTelemetry (traces, métricas e logs) exportando via OTLP/HTTP.
//
// Ativado quando OTEL_EXPORTER_OTLP_ENDPOINT está definida (ex.: http://otel-collector:4318).
// Sem ela, tudo vira no-op — os testes e o `go run` local seguem funcionando sem coletor.
// As variáveis padrão do OTel são respeitadas (OTEL_RESOURCE_ATTRIBUTES, OTEL_TRACES_SAMPLER...).
package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"donation-service/internal/idgen"
)

// Providers devolve o shutdown (flush dos dados pendentes) e, se ativo, um slog.Handler que
// envia os logs ao coletor correlacionados com o trace.
type Providers struct {
	Enabled    bool
	LogHandler slog.Handler
	shutdown   []func(context.Context) error
}

// Shutdown exporta o que estiver em buffer. Chamar no encerramento do processo.
func (p *Providers) Shutdown(ctx context.Context) error {
	var errs []error
	for _, fn := range p.shutdown {
		errs = append(errs, fn(ctx))
	}
	return errors.Join(errs...)
}

func Setup(ctx context.Context, service, version string) (*Providers, error) {
	// W3C traceparent/baggage: o contexto viaja entre serviços (HTTP) e pela fila (atributos SQS).
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))

	p := &Providers{}
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" || os.Getenv("OTEL_SDK_DISABLED") == "true" {
		return p, nil
	}

	res, err := resource.New(ctx,
		resource.WithFromEnv(), // OTEL_RESOURCE_ATTRIBUTES (ex.: deployment.environment=dev)
		resource.WithTelemetrySDK(),
		resource.WithAttributes(
			semconv.ServiceName(service),
			semconv.ServiceVersion(version),
			// Único por processo: réplicas não sobrescrevem as séries umas das outras no Prometheus
			semconv.ServiceInstanceID(idgen.NewUUID()),
		),
	)
	if err != nil {
		return nil, err
	}

	traceExp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(traceExp), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)

	metricExp, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, err
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp, sdkmetric.WithInterval(15*time.Second))),
		sdkmetric.WithResource(res),
	)
	otel.SetMeterProvider(mp)

	logExp, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, err
	}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(logExp)), sdklog.WithResource(res))
	otel.SetLoggerProvider(lp)

	p.Enabled = true
	p.LogHandler = otelslog.NewHandler(service, otelslog.WithLoggerProvider(lp))
	p.shutdown = []func(context.Context) error{tp.Shutdown, mp.Shutdown, lp.Shutdown}
	return p, nil
}

// LogAttrs devolve trace_id/span_id do contexto para incluir nos logs (correlação log ↔ trace).
func LogAttrs(ctx context.Context) []any {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	return []any{"trace_id", sc.TraceID().String(), "span_id", sc.SpanID().String()}
}

// TraceID devolve o trace id do contexto ("" se não houver).
func TraceID(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// Inject serializa o contexto de trace atual (para gravar no outbox ou em atributos SQS).
func Inject(ctx context.Context) map[string]string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return carrier
}

// Extract reconstrói o contexto de trace a partir de um carrier serializado.
func Extract(ctx context.Context, carrier map[string]string) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(carrier))
}
