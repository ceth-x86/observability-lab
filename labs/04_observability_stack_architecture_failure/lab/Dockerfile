FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.work ./
COPY labs/01_telemetry_model_signals/go.mod ./labs/01_telemetry_model_signals/
COPY labs/02_metrics_registry_cardinality/go.mod ./labs/02_metrics_registry_cardinality/
COPY labs/04_observability_stack_architecture_failure/go.mod labs/04_observability_stack_architecture_failure/go.sum* ./labs/04_observability_stack_architecture_failure/
RUN cd labs/04_observability_stack_architecture_failure && go mod download
COPY labs/01_telemetry_model_signals ./labs/01_telemetry_model_signals
COPY labs/02_metrics_registry_cardinality ./labs/02_metrics_registry_cardinality
COPY labs/04_observability_stack_architecture_failure ./labs/04_observability_stack_architecture_failure
RUN CGO_ENABLED=0 go build -trimpath -o /lab-service ./labs/04_observability_stack_architecture_failure/lab/service
FROM scratch
COPY --from=build /lab-service /lab-service
USER 65532:65532
ENTRYPOINT ["/lab-service"]
