package main

import (
	"fmt"
	"github.com/Optherium/ecs-deployer/devenv/app/cli/cmd"
	"os"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
