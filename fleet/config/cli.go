package config

import "infra-tools/proto/fleet/rpc/controller"

// FleetCliConfig contains all flags and config parameters used in cli commands
// weird parameter order is because of struct alignment to optimize size
type FleetCliConfig struct {
	// text file config fields
	RequestTimeout int                            `mapstructure:"req_timeout"`
	FleetAddress   string                         `mapstructure:"fleet_address"`
	WebAppVersion  string                         `mapstructure:"web_app_version"`
	Tracing        TracingConfig                  `mapstructure:"tracing"`
	Identity       controller.EngineerIdentity    `mapstructure:"identity"`
	Microservices  controller.MicroservicesConfig `mapstructure:"microservices"`
	SSL            bool                           `mapstructure:"ssl"`

	// cli flags
	ListAll      bool   `mapstructure:"list_all"`
	Wait         bool   `mapstructure:"wait"`
	GetQuery     string `mapstructure:"get_query"`
	LaunchQuery  string `mapstructure:"launch_query"`
	WaitQuery    string `mapstructure:"wait_query"`
	InstanceType string `mapstructure:"type"`
}
