package controller

import (
	"context"
	"fmt"
	"google.golang.org/grpc/metadata"
	"os"
	"time"
)

// server is used to implement helloworld.GreeterServer.
type Controller struct {
	UnimplementedControllerServer
	shutdown chan os.Signal
}

func NewController(sd chan os.Signal) *Controller {
	return &Controller{shutdown: sd}
}

func (c *Controller) LaunchInstance(ctx context.Context, req *LaunchRequest) (*LaunchReply, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	fmt.Println("request meta: ", md)
	fmt.Println("request Name: ", req.Name)
	time.Sleep(6 * time.Second)
	if ctx.Err() != nil {
		fmt.Println(ctx.Err())
		return nil, ctx.Err()
	}
	return &LaunchReply{Name: req.Name, Ip: "1.1.1.1", Id: "001"}, nil
}

func (c *Controller) GracefulShutdown(ctx context.Context) error {
	// TODO
	return nil
}
