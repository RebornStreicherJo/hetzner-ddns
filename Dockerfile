FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS builder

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