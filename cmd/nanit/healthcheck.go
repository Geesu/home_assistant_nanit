package main

import (
	"fmt"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/app"
	"github.com/indiefan/home_assistant_nanit/pkg/utils"
	"github.com/rs/zerolog"
)

// runHealthcheck is the command "healthcheck": it reads what the running
// program has written about itself, says it in a line, and returns 0 for
// a program that works and 1 for one that does not. It is what the
// HEALTHCHECK of the image runs.
func runHealthcheck() int {
	// Only what goes wrong is logged here: the output belongs to the command
	initLogger()
	zerolog.SetGlobalLevel(zerolog.WarnLevel)
	utils.LoadDotEnvFile()

	filename := utils.EnvVarStr("NANIT_HEALTH_FILE", app.DefaultHealthFile)

	status, err := app.ReadHealthStatus(filename)
	if err != nil {
		fmt.Printf("unhealthy: no report of a running program (%v)\n", err)
		return 1
	}

	healthy, reason := status.Check(time.Now())
	if !healthy {
		fmt.Printf("unhealthy: %v\n", reason)
		return 1
	}

	fmt.Printf("healthy: %v\n", reason)

	return 0
}
