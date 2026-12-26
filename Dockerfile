FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY cmd/ ./cmd/
COPY internal/ ./internal/
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/docsync ./cmd/docsync

FROM alpine:3.24
RUN apk add --no-cache ca-certificates git
COPY --from=builder /out/docsync /usr/local/bin/docsync

ENTRYPOINT ["docsync"]
