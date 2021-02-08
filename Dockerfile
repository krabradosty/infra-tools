FROM golang:1.15-alpine

WORKDIR /src
COPY . .
RUN go mod vendor && go build -o ../ecs-deployer/app && rm -rf /src

WORKDIR /ecs-deployer
CMD ["./app"]