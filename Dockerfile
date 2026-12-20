FROM golang:1.27.4-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./

RUN go mod download

COPY . ./

RUN CGO_ENABLED=0 GOOS=linux GOAMD64=v3 go build -v -ldflags="-s -w" -o dbot ./cmd/dbot/main.go

FROM gcr.io/distroless/static-debian13

ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}
# Pod memory limit is 50Mi; keep the Go heap below it.
ENV GOMEMLIMIT=40MiB

COPY --from=builder /app/dbot /

ENTRYPOINT ["./dbot"]
