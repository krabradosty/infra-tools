FROM golang:1.18-alpine3.16 AS builder
LABEL stage=builder

WORKDIR /src
COPY fleet fleet
COPY proto proto
COPY foundation foundation
COPY go.mod go.sum ./
RUN go mod vendor && go mod verify \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/app ./fleet/app/cli/cli.go \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/sys ./fleet/app/sys/sys.go


FROM alpine:3.16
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
COPY sampleconfig/fleet-cli.yaml sampleconfig/fleet-cli.yaml
COPY tasks/fleet-cli.sh run.sh
RUN chmod 755 run.sh
USER appuser:appuser

ENTRYPOINT ["./run.sh"]
