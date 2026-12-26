FROM golang:1.25-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/paysplit-api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/paysplit-worker ./cmd/worker

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app

COPY --from=builder /out/paysplit-api /app/paysplit-api
COPY --from=builder /out/paysplit-worker /app/paysplit-worker
COPY db/migrations /app/db/migrations

ENV PORT=8080
EXPOSE 8080

CMD ["/app/paysplit-api"]
