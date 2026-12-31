# SchemaPulse — API JSON Breaking-Change Diff & Uptime Monitor

Catch silent breaking JSON API changes, HTTP outages, latency spikes, and expiring TLS certificates before your customers do.

## What's Included

1. **Free Browser Tool & SEO Site (`site/`)**:
   - Paste any baseline and current JSON payload to immediately detect breaking vs. non-breaking changes by JSONPath.
   - Generates a Draft 2020-12 JSON Schema and a copy-ready Markdown diff report locally in your browser (zero data uploaded).
2. **Serverless Monitoring Backend (`backend/`)**:
   - Go AWS Lambda (`linux/arm64`, `provided.al2023`) + DynamoDB (`PAY_PER_REQUEST`) + S3 (90-day lifecycle) + EventBridge (`rate(5 minutes)`).
   - SSRF-hardened outbound polling via `otium-serverless-kit/pkg/safehttp`.
   - Polar.sh Standard Webhooks (`POST /webhooks/polar`) for Starter (`$19/mo`) and Team (`$49/mo`) API key provisioning and revocation.
   - Guardrails built into `template.yaml`: no VPC/NAT/RDS, `ReservedConcurrentExecutions: 5`, HTTP API throttling, 14-day logs, and AWS Budgets `$1`/`$5`/`$10` alerts.

## Local Verification

```bash
npm run test:unit
cd backend && go test -race ./... && make build-lambda
```

---

Independent product by **Otium Labs** (`otiumlabs.dev@gmail.com`). Not affiliated with any third-party API vendor.
