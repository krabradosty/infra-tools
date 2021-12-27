package main

import (
	"fmt"
	"infra-tools/fleet/app/cli/cmd"
	"os"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
