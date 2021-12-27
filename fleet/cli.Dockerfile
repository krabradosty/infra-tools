FROM golang:1.17-alpine3.15 AS builder
LABEL stage=builder

RUN apk update && apk add --no-cache git
WORKDIR /src
COPY fleet fleet
COPY foundation foundation
COPY go.mod .
RUN go mod vendor && go mod verify \
    && GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /src/bin/app ./fleet/app/cli/cli.go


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
COPY sampleconfig/fleet-cli.yaml sampleconfig/fleet-cli.yaml
USER appuser:appuser

# ENTRYPOINT and not CMD because otherwise the command would override the executable and user would have to write
# "docker run -it infra-tools/fleet-cli ./app --config sampleconfig/fleet-cli.yaml list"
# instead of just
# "docker run -it infra-tools/fleet-cli list"
ENTRYPOINT ["./app", "--config", "sampleconfig/fleet-cli.yaml"]
