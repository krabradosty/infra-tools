package rpc

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/jmoiron/sqlx"
	_ "github.com/mwitkow/go-proto-validators" // required to compile proto
	"go.uber.org/zap"
	"infra-tools/fleet/config"
	"infra-tools/fleet/env"
	"infra-tools/fleet/state"
	aws2 "infra-tools/foundation/aws"
	"infra-tools/proto/fleet/rpc/controller"
	"os"
)

// Controller server is used to implement helloworld.GreeterServer.
type Controller struct {
	controller.UnimplementedControllerServer
	devEnvInstancesDB  *state.DevEnvInstances
	engineersDB        *state.Engineers
	githubRunnersDB    *state.GithubRunners
	envBuilder         *env.Builder
	logger             *zap.SugaredLogger
	shutdown           chan os.Signal
	prodEC2Runner      aws2.EC2Runner
	intEC2Runner       aws2.EC2Runner
	devEnvConfig       config.DevEnvsConfig
	githubRunnersConf  config.GithubRunnersConfig
	readinessCallbacks map[int]chan struct{}
}

func NewController(db *sqlx.DB, l *zap.SugaredLogger, sd chan os.Signal, prodEC2Runner, intEC2Runner aws2.EC2Runner, prodConfig aws.Config,
	devEnvC config.DevEnvsConfig, githubRunnersC config.GithubRunnersConfig) *Controller {
	return &Controller{
		devEnvInstancesDB:  state.NewDevEnvInstances(l.With("submodule", "db_devenv_instances"), db),
		engineersDB:        state.NewEngineers(l.With("submodule", "db_engineers"), db),
		githubRunnersDB:    state.NewGithubRunners(l.With("submodule", "db_github_instances"), db),
		envBuilder:         env.NewBuilder(prodConfig, devEnvC.Microservices, devEnvC.Chaincodes, devEnvC.WebAppBuckets, devEnvC.Github.Token),
		prodEC2Runner:      prodEC2Runner,
		intEC2Runner:       intEC2Runner,
		devEnvConfig:       devEnvC,
		githubRunnersConf:  githubRunnersC,
		shutdown:           sd,
		logger:             l,
		readinessCallbacks: make(map[int]chan struct{}),
	}
}

func (c *Controller) GracefulShutdown(_ context.Context) error {
	// TODO handle the shutdown
	return nil
}
