FROM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS builder

WORKDIR /app

COPY go.mod go.sum ./

RUN go mod download

COPY . ./

RUN CGO_ENABLED=0 GOOS=linux GOAMD64=v3 go build -v -ldflags="-s -w" -o dbot ./cmd/dbot/main.go

FROM gcr.io/distroless/static-debian13@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a

ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}
# Pod memory limit is 50Mi; keep the Go heap below it.
ENV GOMEMLIMIT=40MiB

COPY --from=builder /app/dbot /

ENTRYPOINT ["./dbot"]
