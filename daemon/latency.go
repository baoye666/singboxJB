package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// LatencyResult 保存单次节点测速结果。
type LatencyResult struct {
	LatencyMs int    `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// FetchSubscriptionContent 拉取订阅原始内容；若直连失败且本地 mixed 代理可用，则回退走本地代理拉取。
func FetchSubscriptionContent(ctx context.Context, subURL string, tryLocalProxy bool) (string, error) {
	body, err := fetchURLWithTransport(ctx, subURL, nil)
	if err == nil {
		return body, nil
	}
	if !tryLocalProxy {
		return "", err
	}
	proxyURL, _ := url.Parse("http://127.0.0.1:7890")
	proxyTransport := &http.Transport{
		Proxy: http.ProxyURL(proxyURL),
	}
	bodyProxy, proxyErr := fetchURLWithTransport(ctx, subURL, proxyTransport)
	if proxyErr == nil {
		return bodyProxy, nil
	}
	return "", err
}

func fetchURLWithTransport(ctx context.Context, targetURL string, transport *http.Transport) (string, error) {
	client := &http.Client{
		Timeout: 15 * time.Second,
	}
	if transport != nil {
		client.Transport = transport
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "sing-box/1.15.0 (NekoBox)")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// MeasureNodesLatency 并发测试节点 TCP 握手延迟（限流 6 并发以控制线程数）。
func MeasureNodesLatency(ctx context.Context, nodes []Node) map[string]LatencyResult {
	results := make(map[string]LatencyResult, len(nodes))
	if len(nodes) == 0 {
		return results
	}

	var mu sync.Mutex
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup

	for _, n := range nodes {
		wg.Add(1)
		go func(node Node) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			addr := net.JoinHostPort(node.Server, strconv.Itoa(node.Port))
			start := time.Now()
			dialer := net.Dialer{Timeout: 3 * time.Second}
			conn, err := dialer.DialContext(ctx, "tcp", addr)
			elapsed := int(time.Since(start).Milliseconds())
			if elapsed <= 0 {
				elapsed = 1
			}

			var res LatencyResult
			if err != nil {
				res = LatencyResult{
					LatencyMs: -1,
					Error:     err.Error(),
				}
			} else {
				_ = conn.Close()
				res = LatencyResult{LatencyMs: elapsed}
			}

			mu.Lock()
			results[node.ID] = res
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	return results
}
