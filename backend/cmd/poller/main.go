package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/safehttp"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/monitor"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/store"
)

type PollResult struct {
	MonitorsChecked int `json:"monitors_checked"`
	BreakingFound   int `json:"breaking_found"`
	AlertsSent      int `json:"alerts_sent"`
}

func run(ctx context.Context) (PollResult, error) {
	st, err := buildStore(ctx)
	if err != nil {
		return PollResult{}, err
	}
	monitors, err := st.ListAllEnabledMonitors(ctx)
	if err != nil {
		return PollResult{}, err
	}

	runner := monitor.NewRunner(safehttp.NewClient())
	res := PollResult{MonitorsChecked: len(monitors)}
	for _, mon := range monitors {
		entry, err := runner.Check(ctx, st, mon)
		if err != nil {
			log.Printf("warn: monitor %s check error: %v", mon.ID, err)
			continue
		}
		if entry.BreakingCount > 0 {
			res.BreakingFound += entry.BreakingCount
		}
		if entry.AlertSent {
			res.AlertsSent++
		}
	}
	return res, nil
}

func buildStore(ctx context.Context) (store.Store, error) {
	if os.Getenv("STORE_MODE") == "dynamo" {
		cfg, err := awsconfig.LoadDefaultConfig(ctx)
		if err != nil {
			return nil, err
		}
		return store.NewDynamoStore(cfg, os.Getenv("TABLE_NAME")), nil
	}
	return store.NewMemoryStore(), nil
}

func main() {
	if os.Getenv("AWS_LAMBDA_FUNCTION_NAME") != "" {
		lambda.Start(run)
		return
	}
	res, err := run(context.Background())
	if err != nil {
		log.Fatalf("poller failed: %v", err)
	}
	log.Printf("poller completed: %+v", res)
}
