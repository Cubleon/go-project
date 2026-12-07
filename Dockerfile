FROM golang:1.22.12-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY docs/ ./docs/
COPY internal/ ./internal/
RUN go build -trimpath -o /out/order-api ./cmd/api && \
    go build -trimpath -o /out/order-backend ./cmd/orders

FROM alpine:3.23 AS runtime
USER 10001:10001

FROM runtime AS api
COPY --from=build /out/order-api /usr/local/bin/order-api
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/order-api"]

FROM runtime AS orders
COPY --from=build /out/order-backend /usr/local/bin/order-backend
EXPOSE 50051
ENTRYPOINT ["/usr/local/bin/order-backend"]
