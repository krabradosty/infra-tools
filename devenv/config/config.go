package config

import (
	"context"
	"github.com/Optherium/ecs-deployer/foundation/config"
	"github.com/Optherium/ecs-deployer/foundation/database"
	"github.com/pkg/errors"
)

const (
	DefaultConfigPath = "./sampleconfig/devenv.yaml"
)

type GlobalConfig struct {
	EC2      EC2Config
	Engineer EngineerConfig
	Port     int
	Postgres database.Config
}

type EC2Config struct {
	Region   string
	Type     string
	AMI      string
	Subnets  []string
	SG       []string
	IAM      string
	Tags     map[string]string
	KeyName  string `mapstructure:"key"`
	UserData string
}

type EngineerConfig struct {
	InstanceLimit int `mapstructure:"instance_limit"`
}

func Load(ctx context.Context, path string) (*GlobalConfig, error) {
	v, err := config.LoadConfig(ctx, path)
	if err != nil {
		return nil, errors.Wrap(err, "fail to load devenv config file")
	}

	globalConf := new(GlobalConfig)
	if err = v.Unmarshal(globalConf); err != nil {
		return nil, errors.Wrap(err, "fail to parse devenv config file")
	}

	return globalConf, nil
}

type Microservice struct {
	Name string
	Repo string
}

type Chaincode struct {
	Name          string
	Repo          string
	MsVersionsKey string
}

var AllMicroservices = []Microservice{
	{
		Name: "aml",
		Repo: "aml-service",
	},
	{
		Name: "autopayment",
		Repo: "autopayment-service",
	},
	{
		Name: "backoffice",
		Repo: "banking-backoffice",
	},
	{
		Name: "backofficePfsRest",
		Repo: "banking-backoffice-pfs-rest",
	},
	{
		Name: "bankingKernel",
		Repo: "banking-kernel",
	},
	{
		Name: "cardToken",
		Repo: "card-token-service",
	},
	{
		Name: "channelsListener",
		Repo: "channels-listener-service",
	},
	{
		Name: "clientEvent",
		Repo: "client-events-service",
	},
	{
		Name: "clientGateway",
		Repo: "client-api-gateway",
	},
	{
		Name: "document",
		Repo: "document-service",
	},
	{
		Name: "dvs",
		Repo: "dvs-service",
	},
	{
		Name: "email",
		Repo: "email-service",
	},
	{
		Name: "kybBackend",
		Repo: "kyb-backend",
	},
	{
		Name: "migration",
		Repo: "migration-service",
	},
	{
		Name: "pdf",
		Repo: "pdf-service",
	},
	{
		Name: "phone",
		Repo: "phone-service",
	},
	{
		Name: "push",
		Repo: "push-service",
	},
	{
		Name: "subscriptionScheduler",
		Repo: "subscription-scheduler-service",
	},
	{
		Name: "task",
		Repo: "task-service",
	},
	{
		Name: "universalTxFee",
		Repo: "universal-tx-fee-trigger",
	},
}

var AllChaincodes = []Chaincode{
	{
		Name:          "kyc",
		Repo:          "kyc-chaincode",
		MsVersionsKey: "kyc-cc",
	},
}
