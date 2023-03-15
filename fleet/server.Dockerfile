FROM golang:1.19-alpine3.16 AS builder
LABEL stage=builder

RUN apk add build-base

WORKDIR /src
COPY fleet fleet
COPY proto proto
COPY foundation foundation
COPY go.mod go.sum ./
RUN go mod vendor && go mod verify \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/server ./fleet/app/server/server.go \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/migrate ./fleet/app/migrate/migrate.go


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
COPY sampleconfig/fleet.yaml sampleconfig/fleet.yaml
COPY fleet/state/schema fleet/state/schema
COPY tasks/fleet.sh run.sh
RUN chmod 755 run.sh
USER appuser:appuser

ENTRYPOINT ["./run.sh"]
