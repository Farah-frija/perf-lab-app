// pricing-engine (Service B) — price calculation for order-api.
//
// No observability library on purpose: Beyla (eBPF) measures every request from the kernel.
//
// Fault injection through env vars (change with `kubectl set env`, no rebuild):
//   ERROR_RATE       0..1   share of requests answered with HTTP 500        (Part 3: 0.10)
//   BASE_LATENCY_MS  int    normal processing delay                         (Part 4.1: 15)
//   SLOW_RATE        0..1   share of requests that take SLOW_LATENCY_MS     (Part 4.1: 0.05)
//   SLOW_LATENCY_MS  int    delay of a slow request                         (Part 4.1: 600)
//   CPU_ITERATIONS   int    SHA-256 rounds per request = real CPU work      (Part 4.2)
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"log"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"time"
)

type config struct {
	errorRate     float64
	baseLatency   time.Duration
	slowRate      float64
	slowLatency   time.Duration
	cpuIterations int
}

func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

// burnCPU does a FIXED amount of work (not "spin for N ms").
// Under a CPU limit the kernel throttles the container, so the same work takes longer:
// that is the saturation effect we want to observe in Part 4.2.
func burnCPU(iterations int, seed string) [32]byte {
	sum := sha256.Sum256([]byte(seed))
	for i := 0; i < iterations; i++ {
		sum = sha256.Sum256(sum[:])
	}
	return sum
}

// unitPrice is deterministic per item, so the same item always has the same price.
func unitPrice(item string) float64 {
	h := sha256.Sum256([]byte(item))
	return float64(binary.BigEndian.Uint16(h[:2])%9000+1000) / 100 // 10.00 .. 99.99
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func main() {
	cfg := config{
		errorRate:     envFloat("ERROR_RATE", 0),
		baseLatency:   time.Duration(envInt("BASE_LATENCY_MS", 10)) * time.Millisecond,
		slowRate:      envFloat("SLOW_RATE", 0),
		slowLatency:   time.Duration(envInt("SLOW_LATENCY_MS", 0)) * time.Millisecond,
		cpuIterations: envInt("CPU_ITERATIONS", 0),
	}
	log.Printf("pricing-engine config: %+v", cfg)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /price", func(w http.ResponseWriter, r *http.Request) {
		item := r.URL.Query().Get("item")
		qty, err := strconv.Atoi(r.URL.Query().Get("qty"))
		if item == "" || err != nil || qty <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "item and qty>0 required"})
			return
		}

		burnCPU(cfg.cpuIterations, item)

		// Latency profile: either a slow request (GC pause / I/O lock simulation) or the normal one.
		if rand.Float64() < cfg.slowRate {
			time.Sleep(cfg.slowLatency)
		} else {
			time.Sleep(cfg.baseLatency)
		}

		if rand.Float64() < cfg.errorRate {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "injected failure"})
			return
		}

		price := unitPrice(item)
		writeJSON(w, http.StatusOK, map[string]any{
			"item":       item,
			"qty":        qty,
			"unit_price": price,
			"total":      price * float64(qty),
		})
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}
