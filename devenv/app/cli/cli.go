package main

import "github.com/Optherium/ecs-deployer/devenv/app/cli/cmd"

func main() {
	if err := cmd.Execute(); err != nil {
		panic(err)
	}
}
