# Part 1 — Lab setup summary

> TP: RED-metric analysis on a microservice chain with eBPF
> Status (2026-11-29): **Part 1.1 and 1.2 done.** Cluster up, monitoring stack deployed and scraping. Next: Part 1.3.

---

## 1. What we built

```
Windows 11
└── WSL2 (Ubuntu-22.04)            ← where we run kubectl, helm, kind, k6
    └── Docker Desktop engine
        └── container "perf-lab-control-plane"   ← the single Kubernetes node (kind)
            ├── kubelet + containerd
            └── pods
                ├── namespace monitoring: Prometheus, Grafana, operator, kube-state-metrics
                └── (later) order-api, pricing-engine, Beyla
```

**Key idea:** a kind "node" is just a Docker container. Every pod runs in it and shares the **WSL2 Linux kernel**. That shared kernel lets Beyla (eBPF), in Part 2, observe all services without any SDK in their code.

---

## 2. Tools installed (in `~/.local/bin`)

| Tool | Role |
|---|---|
| **kind** | Creates a Kubernetes cluster where each node is a Docker container |
| **kubectl** | Talks to the Kubernetes API (create, inspect, delete objects) |
| **helm** | Kubernetes package manager: installs kube-prometheus-stack in one command |
| **k6** | Load generator (Part 3): sends HTTP traffic and measures from the client side |

## 3. Project layout (`~/perf-lab`)

| Path | Content |
|---|---|
| `k8s/kind-config.yaml` | Cluster definition (1 node + port mappings) |
| `k8s/monitoring/kube-prometheus-stack-values.yaml` | Helm values for the monitoring stack |
| `services/order-api`, `services/pricing-engine` | Microservice A and B (later) |
| `load/` | k6 scenarios (later) |
| `grafana/`, `report/` | Dashboard export, analysis and measurements |

---

## 4. What we configured and why

### 4.1 kind cluster — `k8s/kind-config.yaml`

- **1 node** (`perf-lab-control-plane`), Kubernetes v1.35.0.
- **`extraPortMappings`** connect Windows/WSL `localhost` to ports inside the node container:

| Host port | Node port | Target | Used for |
|---|---|---|---|
| 30080 | 30080 | order-api (later) | k6 load traffic |
| 30300 | 30300 | Grafana | Dashboards |
| 30900 | 30900 | Prometheus | Queries, targets page |

**Why not `kubectl port-forward`?** It's temporary (dies with the terminal) and pushes all traffic through one tunnel via the API server. Under load that tunnel becomes the bottleneck and skews latency results. NodePorts follow the normal Kubernetes network path.

### 4.2 Monitoring stack — Helm release `kps` (chart `kube-prometheus-stack` 94.2.0)

| Setting | Value | Why |
|---|---|---|
| `alertmanager.enabled` | false | No alerting in this TP |
| `defaultRules.create` | false | Hundreds of rules evaluated continuously would add CPU noise to measurements |
| `nodeExporter.enabled` | false | Host metrics not needed; cAdvisor gives per-container CPU |
| `kubeEtcd / kubeScheduler / kubeControllerManager / kubeProxy` | disabled | On kind they listen on 127.0.0.1 only, so they would show as permanently DOWN targets |
| `prometheus.service` | NodePort **30900** | Matches the kind port mapping |
| `scrapeInterval` / `evaluationInterval` | **5s** (default 30s) | `rate(...[1m])` gets 12 samples instead of 2, giving smoother RED graphs |
| `retention` | 2d | Lab only, no persistent volume: record results right after each test |
| `serviceMonitorSelectorNilUsesHelmValues` / `podMonitor…` | false | Prometheus accepts **any** ServiceMonitor, not only ones labelled with this release. Needed for Beyla's ServiceMonitor in Part 2 |
| `grafana.service` | NodePort **30300** | Matches the kind port mapping |
| `grafana.adminPassword` | `perflab` | Lab only |
| `prometheusOperator.admissionWebhooks.enabled` | false | See problem 1 below |
| `prometheusOperator.tls.enabled` | false | See problem 1 below |

**Access:**
- Grafana → http://localhost:30300 (user `admin` / password `perflab`)
- Prometheus → http://localhost:30900 (targets page: `/targets`)

---

## 5. How things communicate

```mermaid
flowchart LR
  B[Browser on Windows] -->|localhost:30300| G[Grafana pod]
  B -->|localhost:30900| P[Prometheus pod]
  G -->|PromQL queries, in-cluster Service| P
  O[Prometheus Operator] -->|watches ServiceMonitors, writes scrape config| P
  P -->|scrape /metrics every 5s| K[kubelet + cAdvisor :10250]
  P -->|scrape| KSM[kube-state-metrics :8080]
  P -->|scrape| API[API server :6443]
  P -->|scrape| DNS[CoreDNS :9153]
  P -->|scrape| SELF[Grafana, operator, Prometheus itself]
```

### 5.1 Outside → inside (how the browser reaches Grafana)

```
browser  →  localhost:30300  →  [kind extraPortMapping]  →  node container :30300
         →  [NodePort Service kps-grafana]  →  Grafana pod :3000
```
The two pieces work together: the **port mapping** gets traffic into the node, and the **NodePort Service** routes it to the pod. Remove either one and access breaks.

### 5.2 Networks involved

| Network | Range | Who lives there |
|---|---|---|
| Docker `kind` network | `172.21.0.0/16` | The node container (`172.21.0.2`) |
| Pod network | `10.244.0.0/16` | Every pod (`10.244.0.x`) |
| Service network | ClusterIPs | Stable virtual IPs in front of pods |

### 5.3 How Prometheus knows what to scrape (pull model)

1. The Helm chart creates **ServiceMonitor** objects, one per source. Each says: "scrape Services with label X, port Y, path `/metrics`".
2. The **Prometheus Operator** watches ServiceMonitors and generates Prometheus scrape config from them.
3. Prometheus uses **Kubernetes service discovery** to resolve each Service to its current pod IPs, then sends an HTTP `GET /metrics` to each one every 5 s.
4. When a pod restarts with a new IP, discovery updates the target automatically.

So adding a new source later (the app, Beyla) means **adding one ServiceMonitor**, not editing Prometheus config.

### 5.4 Current scrape targets — 12 targets, all UP

| Job | Endpoint | What it gives us |
|---|---|---|
| kubelet (×3) | `172.21.0.2:10250` `/metrics`, `/metrics/cadvisor`, `/metrics/probes` | **Per-container CPU, memory, network, CPU throttling** (key for Part 4) |
| kube-state-metrics | `10.244.0.2:8080` | Object state: replicas, restarts, requests/limits |
| apiserver | `172.21.0.2:6443` | Kubernetes API request rate and latency |
| coredns (×2) | `10.244.0.3/5:9153` | In-cluster DNS queries |
| Prometheus (×2), operator, Grafana | `10.244.0.4/6/8` | Health of the monitoring stack itself |

---

## 6. Problems hit and how we fixed them

| # | Symptom | Root cause | Fix |
|---|---|---|---|
| 1 | Admission-webhook cert-gen job stuck in `ImagePullBackOff`; operator couldn't start without its TLS cert | The webhook's certificate generator image couldn't be pulled, and the operator's TLS cert depended on that same job | Disabled `admissionWebhooks` and operator `tls` (plain HTTP, in-cluster only). Only loses early validation of ServiceMonitor/PrometheusRule objects |
| 2 | All pods `ImagePullBackOff`: `dial tcp …:443: i/o timeout` on docker.io, ghcr.io, quay.io | **Docker Desktop's network was broken** (engine had been running 2 days and hung). WSL itself had internet; every container didn't | Diagnosed by comparing egress: WSL → OK, kind node → timeout, plain container → timeout. Fixed by **restarting Docker Desktop**. The kind node restarted on its own |
| 3 | `helm list` showed release `failed` while all pods were Running | `helm install --wait` hit its 10 min timeout while images couldn't download | `helm upgrade kps … --reuse-values --wait` re-applied the same values, so revision 2 is `deployed` |

**Lesson for diagnosis:** when every image pull times out, test network egress layer by layer (host → node container → plain container) before touching Kubernetes config.

---

## 7. Useful commands

```bash
kubectl get nodes                                   # cluster up?
kubectl get pods -n monitoring                      # stack healthy?
helm list -n monitoring                             # release status
kubectl get servicemonitors -n monitoring           # what Prometheus scrapes
kubectl get events -n monitoring --field-selector type=Warning --sort-by=.lastTimestamp
docker port perf-lab-control-plane                  # host ↔ node port mappings
```

## 8. Next — Part 1.3
Deploy the two microservices (order-api → pricing-engine), with no telemetry library in their code.
