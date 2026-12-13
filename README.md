# perf-lab-app — code, images and load tests

RED metrics on a microservice chain observed with eBPF (Grafana Beyla), no telemetry SDK in the services.

```
k6 ──▶ order-api (Python/FastAPI) ──▶ pricing-engine (Go)
```

This repo holds **what we build**. What runs in the cluster lives in
**[perf-lab-gitops](https://github.com/farah-frija/perf-lab-gitops)**, which Argo CD syncs.

| Folder | Content |
|---|---|
| `services/order-api/` | Python FastAPI service A: `POST /order` → calls B |
| `services/pricing-engine/` | Go service B: `GET /price`, configurable latency, errors and CPU work |
| `load/` | k6 scenarios (`order.js`: constant arrival rate) |
| `report/` | measurements (`<scenario>.json` written by k6) and the analysis report |
| `.github/workflows/` | CI: build images → GHCR → update the tag in perf-lab-gitops |

## Flow

1. A push that changes `services/<name>/**` builds that image and pushes
   `ghcr.io/farah-frija/<name>:<commit>`.
2. CI writes the new tag into perf-lab-gitops (`kustomize edit set image`).
3. Argo CD (in the cluster) picks it up within a minute and rolls out the new pods.

## Run a load test

From the repo root, with the cluster running:

```bash
k6 run load/order.js                          # 50 req/s for 3 min, scenario "baseline"
SCENARIO=errors10 k6 run load/order.js        # same load, saved as report/errors10.json
```
