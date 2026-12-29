FROM golang:1.26.12-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
    -o cloud-efficiency-engine \
    ./cmd/api

FROM alpine:3.22.8@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f

# The November base predates the December BusyBox and OpenSSL fixes.
# Enforce the patched minimums while allowing newer fixes from v3.22.
RUN apk add --no-cache --upgrade \
    'busybox>=1.37.0-r24' \
    'busybox-binsh>=1.37.0-r24' \
    'ssl_client>=1.37.0-r24' \
    'libcrypto3>=3.5.10-r0' \
    'libssl3>=3.5.10-r0'

RUN addgroup -S -g 10001 appgroup \
    && adduser -S -D -H -u 10001 -G appgroup appuser

WORKDIR /app

COPY --from=builder /app/cloud-efficiency-engine .

RUN chown appuser:appgroup /app/cloud-efficiency-engine

USER appuser:appgroup

EXPOSE 8080

ENTRYPOINT ["./cloud-efficiency-engine"]
