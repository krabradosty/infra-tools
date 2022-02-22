FROM golang:1.17-alpine3.15 AS builder
LABEL stage=builder

RUN apk update && apk add --no-cache git
WORKDIR /src
COPY ec2scheduler ec2scheduler
COPY foundation foundation
COPY go.mod .
RUN go mod vendor && go mod verify \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/app ./ec2scheduler/app/main.go


FROM alpine:3.15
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
