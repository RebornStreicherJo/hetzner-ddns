FROM golang:1.25-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY main.go .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /hetzner-ddns .

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /hetzner-ddns /hetzner-ddns

USER nonroot:nonroot

ENTRYPOINT ["/hetzner-ddns"]