FROM golang:1.27.4-alpine AS builder

WORKDIR /app

# Copiar archivos de módulos primero para cachear dependencias
COPY services/common/go.mod services/common/go.sum* ./services/common/
COPY infrastructure/go.mod infrastructure/go.sum* ./infrastructure/
COPY services/post-service/go.mod services/post-service/go.sum* ./services/post-service/

# Descargar dependencias
WORKDIR /app/services/post-service
RUN go mod download

# Copiar el código fuente necesario
WORKDIR /app
COPY services/common ./services/common
COPY infrastructure ./infrastructure
COPY services/post-service ./services/post-service

# Compilar binario estático para Linux
WORKDIR /app/services/post-service
RUN CGO_ENABLED=0 GOOS=linux go build -o post-service .

FROM alpine:latest

RUN apk --no-cache add ca-certificates \
    && addgroup -S -g 10001 meloop \
    && adduser -S -u 10001 -G meloop meloop

WORKDIR /app

COPY --from=builder --chown=10001:10001 /app/services/post-service/post-service .
COPY --from=builder --chown=10001:10001 /app/services/post-service/config ./config

USER 10001:10001

EXPOSE 8084

CMD ["./post-service"]
