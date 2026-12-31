package main

import (
	"context"
	"log"
	"os"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/lambdahttp"
	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/safehttp"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/api"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/store"
)

func main() {
	ctx := context.Background()
	st, err := buildStore(ctx)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}

	h := api.NewHandler(api.Config{
		Store:              st,
		PolarWebhookSecret: os.Getenv("POLAR_WEBHOOK_SECRET"),
		HTTPClient:         safehttp.NewClient(),
		AllowOrigin:        os.Getenv("CORS_ALLOW_ORIGIN"),
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8082"
	}
	log.Printf("schemapulse-backend listening (addr=:%s, store=%s)", port, os.Getenv("STORE_MODE"))
	if err := lambdahttp.Serve(":"+port, h); err != nil {
		log.Fatalf("server exited: %v", err)
	}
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
