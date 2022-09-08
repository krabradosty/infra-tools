FROM golang:1.18-alpine3.16 AS builder
LABEL stage=builder

WORKDIR /src
COPY ec2scheduler ec2scheduler
COPY foundation foundation
COPY go.mod go.sum ./
RUN go mod vendor && go mod verify \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/app ./ec2scheduler/app/main.go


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
COPY sampleconfig/ec2scheduler.yaml sampleconfig/ec2scheduler.yaml
USER appuser:appuser

ENTRYPOINT ["./app"]
