package main

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/olekukonko/tablewriter"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Config struct {
	prometheusUrl   string
	lokiUrl         string
	prometheusQuery string
	lokiQuery       string
	queries         int
	workers         int
}

var (
	logCount     uint64
	metricsCount uint64
	logFile      *os.File
)

var latencyHist = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Namespace: "benchmark",
		Name:      "query_latency_seconds",
	},
	[]string{"backend", "worker"},
)

func main() {
	var err error

	logPath := os.Getenv("LOG_PATH")
	if logPath == "" {
		logPath = "./logs/app.log"
	}
	logFile, err = os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		panic(err)
	}

	log.SetOutput(logFile)

	cfg := &Config{
		prometheusUrl:   "http://prometheus:9090/api/v1/query",
		lokiUrl:         "http://loki:3100/loki/api/v1/query",
		prometheusQuery: `sum(rate(benchmark_query_latency_seconds_bucket[30m]))`,
		lokiQuery:       `count_over_time({job="api"} |= "ERROR" [30m])`,
		queries:         5000,
		workers:         50,
	}

	prometheus.MustRegister(latencyHist)

	go serveMetrics()

	fmt.Println("Metrics available at :2112/metrics")

	tui(cfg)
}

// -------------------- Benchmark Runner --------------------

func runBench(url, query string, cfg *Config) []time.Duration {
	jobs := make(chan struct{}, cfg.queries)
	results := make(chan time.Duration, cfg.queries)
	client := &http.Client{Timeout: 10 * time.Second}

	for i := 0; i < cfg.workers; i++ {
		go worker(client, url, query, jobs, results)
	}

	for i := 0; i < cfg.queries; i++ {
		jobs <- struct{}{}
	}

	close(jobs)
	var latency []time.Duration

	for i := 0; i < cfg.queries; i++ {
		latency = append(latency, <-results)
	}

	return latency
}

func runAndPrint(cfg *Config) {
	start := time.Now()
	fmt.Println("Running benchmark…")
	prometheus := runBench(cfg.prometheusUrl, cfg.prometheusQuery, cfg)
	loki := runBench(cfg.lokiUrl, cfg.lokiQuery, cfg)
	total := time.Since(start)

	printTable(prometheus, loki)
	fmt.Printf("\nTotal wall-clock time: %s\n", total)
	fmt.Printf("Queries: %d | Workers: %d\n", cfg.queries, cfg.workers)
}

// -------------------- Output --------------------

func printTable(prometheus, loki []time.Duration) {
	slices.Sort(prometheus)
	slices.Sort(loki)
	table := tablewriter.NewWriter(os.Stdout)
	table.Append([]string{
		"Backend", "p50", "p90", "p99",
	})

	table.Append([]string{"Prometheus", percentile(prometheus, 50), percentile(prometheus, 90), percentile(prometheus, 99)})
	table.Append([]string{"Loki", percentile(loki, 50), percentile(loki, 90), percentile(loki, 99)})

	table.Render()
}

func percentile(data []time.Duration, pct int) string {
	idx := (len(data) * pct) / 100
	if idx >= len(data) {
		idx = len(data) - 1
	}

	return data[idx].String()
}

// -------------------- Helpers --------------------

func worker(
	client *http.Client,
	url string,
	query string,
	jobs <-chan struct{},
	results chan<- time.Duration,
) {
	for range jobs {
		start := time.Now()

		req, err := http.NewRequest("GET", url, nil)

		if err != nil {
			results <- 0
			continue
		}

		q := req.URL.Query()
		q.Add("query", query)
		req.URL.RawQuery = q.Encode()
		resp, err := client.Do(req)

		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}

		dur := time.Since(start)
		results <- dur
	}
}

func generateLogs(n int) {
	for i := 0; i < n; i++ {
		atomic.AddUint64(&logCount, 1)
		reqID := fmt.Sprintf("req-%d-%d", time.Now().UnixNano(), i)

		if i%10 == 0 {
			log.Printf("ERROR request_id=%s failed to process", reqID)
		} else {
			log.Printf("INFO request_id=%s processed", reqID)
		}
	}
}

func generateMetrics(n int) {
	for i := 0; i < n; i++ {
		atomic.AddUint64(&metricsCount, 1)
		latencyHist.
			WithLabelValues("synthetic", "manual").
			Observe(float64(i%100) / 1000.0)
	}
}

// -------------------- Terminal interface --------------------

func tui(cfg *Config) {
	scanner := bufio.NewScanner(os.Stdin)

	for {
		fmt.Printf(
			"Totals → logs: %d | metrics: %d\n",
			atomic.LoadUint64(&logCount),
			atomic.LoadUint64(&metricsCount),
		)
		fmt.Println()
		fmt.Println("=== Benchmark Menu ===")
		fmt.Println("1) Run benchmark")
		fmt.Println("2) Update query load")
		fmt.Println("3) Update total workers")
		fmt.Println("4) Generate logs (1k)")
		fmt.Println("5) Generate logs (100k)")
		fmt.Println("6) Generate logs (10M)")
		fmt.Println("7) Generate metrics (100k)")
		fmt.Println("8) Generate metrics (100M)")
		fmt.Println("q) Quit")
		fmt.Print("> ")

		if !scanner.Scan() {
			// stdin closed or not interactive — just keep waiting
			time.Sleep(100 * time.Millisecond)
			continue
		}

		input := strings.TrimSpace(scanner.Text())

		switch input {
		case "1":
			runAndPrint(cfg)

		case "2":
			fmt.Print("New total queries: ")
			if !scanner.Scan() {
				fmt.Println("Failed to read input")
				break
			}

			queryCount, err := strconv.Atoi(strings.TrimSpace(scanner.Text()))
			if err != nil {
				fmt.Println("Invalid number")
				break
			}

			if queryCount <= 0 {
				fmt.Println("Query count must be > 0")
				break
			}

			cfg.queries = queryCount

		case "3":
			fmt.Print("New worker count: ")
			if !scanner.Scan() {
				fmt.Println("Failed to read input")
				break
			}

			workerCount, err := strconv.Atoi(strings.TrimSpace(scanner.Text()))
			if err != nil {
				fmt.Println("Invalid number")
				break
			}

			if workerCount <= 0 {
				fmt.Println("Worker count must be > 0")
				break
			}

			cfg.workers = workerCount

		case "4":
			fmt.Println("Generating 1,000 logs…")
			generateLogs(1_000)

		case "5":
			fmt.Println("Generating 100,000 logs…")
			generateLogs(100_000)

		case "6":
			fmt.Println("Generating 10,000,000 logs…")
			generateLogs(10_000_000)

		case "7":
			fmt.Println("Generating 100,000 metrics…")
			generateMetrics(100_000)

		case "8":
			fmt.Println("Generating 100,000,000 metrics…")
			generateMetrics(100_000_000)

		case "q":
			fmt.Println("Exiting…")
			os.Exit(0)

		default:
			fmt.Println("Unknown option")
		}
	}
}

func serveMetrics() {
	http.Handle("/metrics", promhttp.Handler())
	log.Fatal(http.ListenAndServe(":2112", nil))
}
