# syntax=docker/dockerfile:1
#
# Imagen de SurgiStock para demo en Render (y cualquier PaaS con Docker).
# El binario es estático (SQLite pure-Go), así que la imagen final es Alpine.

FROM golang:1.26-alpine AS build
WORKDIR /src

# Copiar primero los módulos para aprovechar la caché de capas.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/surgistock ./cmd/server

FROM alpine:3.22

# ca-certificates para HTTPS saliente, tzdata para las fechas locales.
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -H -u 10001 app \
    && mkdir -p /app/data \
    && chown -R app:app /app

WORKDIR /app
COPY --from=build /out/surgistock /app/surgistock

USER app

# PORT=8080 sirve para `docker run` local; Render inyecta su propio PORT y lo
# sobrescribe. config.Load escucha en 0.0.0.0:$PORT cuando SURGISTOCK_ADDR no
# está definida.
ENV SURGISTOCK_DATA_DIR=/app/data \
    PORT=8080 \
    TZ=America/Caracas

EXPOSE 8080

CMD ["/app/surgistock"]
