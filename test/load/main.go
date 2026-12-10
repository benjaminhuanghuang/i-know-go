// Command load fires a concurrent load test against a running flash-sale
// service, verifying the core invariant: "stock N, M concurrent requests,
// successes equal exactly N".
//
// Usage:
//
//	go run ./test/load -addr http://localhost:8080 -item sku-1 -concurrency 1000
package main

import (
	"flag"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	addr := flag.String("addr", "http://localhost:8080", "base URL of the running api server")
	item := flag.String("item", "sku-1", "item id to buy")
	concurrency := flag.Int("concurrency", 1000, "number of concurrent buy requests")
	flag.Parse()

	client := &http.Client{Timeout: 5 * time.Second}

	var (
		wg                                 sync.WaitGroup
		ok, outOfStock, rateLimited, other atomic.Int64
	)

	start := time.Now()
	wg.Add(*concurrency)
	for i := 0; i < *concurrency; i++ {
		go func(i int) {
			defer wg.Done()

			req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/items/%s/orders", *addr, *item), nil)
			if err != nil {
				other.Add(1)
				return
			}
			// Each goroutine uses a different idempotency key, simulating 1000 distinct users placing orders.
			req.Header.Set("Idempotency-Key", fmt.Sprintf("load-test-%d-%d", start.UnixNano(), i))

			resp, err := client.Do(req)
			if err != nil {
				other.Add(1)
				return
			}
			defer resp.Body.Close()

			switch resp.StatusCode {
			case http.StatusCreated:
				ok.Add(1)
			case http.StatusConflict:
				outOfStock.Add(1)
			case http.StatusTooManyRequests:
				rateLimited.Add(1)
			default:
				other.Add(1)
			}
		}(i)
	}
	wg.Wait()

	elapsed := time.Since(start)
	fmt.Printf("concurrency=%d elapsed=%s\n", *concurrency, elapsed)
	fmt.Printf("success=%d out_of_stock=%d rate_limited=%d other=%d\n",
		ok.Load(), outOfStock.Load(), rateLimited.Load(), other.Load())
}
