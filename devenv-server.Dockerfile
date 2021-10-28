FROM golang:1.16-alpine3.13 AS builder
LABEL stage=builder

RUN apk update && apk add --no-cache git
WORKDIR /src
COPY devenv devenv
COPY foundation foundation
COPY go.mod .
RUN go mod vendor && go mod verify \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/app ./devenv/app/server/server.go


FROM alpine:3.13
# Create appuser.
ENV USER=appuser
ENV UID=10001
RUN adduser \
    --disabled-password \
    --gecos "" \
    --home "/nonexistent" \
    --shell "/sbin/nologin" \
    --no-create-home \
    --uid "${UID}" \
    "${USER}"

WORKDIR /src
COPY --from=builder /src/bin/ ./
COPY sampleconfig/devenv.yaml sampleconfig/devenv.yaml
USER appuser:appuser

ENTRYPOINT ["./app"]
