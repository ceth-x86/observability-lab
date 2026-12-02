FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.work ./
COPY 01_telemetry_model_signals/go.mod ./01_telemetry_model_signals/
COPY 02_metrics_registry_cardinality/go.mod ./02_metrics_registry_cardinality/
COPY 04_observability_stack_architecture_failure/go.mod 04_observability_stack_architecture_failure/go.sum* ./04_observability_stack_architecture_failure/
RUN cd 04_observability_stack_architecture_failure && go mod download
COPY 01_telemetry_model_signals ./01_telemetry_model_signals
COPY 02_metrics_registry_cardinality ./02_metrics_registry_cardinality
COPY 04_observability_stack_architecture_failure ./04_observability_stack_architecture_failure
RUN CGO_ENABLED=0 go build -trimpath -o /lab-service ./04_observability_stack_architecture_failure/lab/service
FROM scratch
COPY --from=build /lab-service /lab-service
USER 65532:65532
ENTRYPOINT ["/lab-service"]
