package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LatencyResult 保存单次节点测速结果。
type LatencyResult struct {
	LatencyMs int    `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// SubscriptionFetchResult 保存一次成功拉取的订阅正文与可选流量信息。
type SubscriptionFetchResult struct {
	Body     string
	UserInfo *SubscriptionUserInfo
}

var (
	subscriptionURLPattern    = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s"'<>]+`)
	subscriptionSecretPattern = regexp.MustCompile(`(?i)\b(token|key|password|passwd|pwd|uuid|secret|auth|sub)=([^&\s;]+)`)
)

// redactSubscriptionText 统一隐藏错误文本中可能出现的链接与凭据参数。
func redactSubscriptionText(text string) string {
	if text == "" {
		return text
	}
	redacted := subscriptionURLPattern.ReplaceAllString(text, "[链接已隐藏]")
	return subscriptionSecretPattern.ReplaceAllString(redacted, "$1=[已隐藏]")
}

// sanitizeFetchError 剥离 *url.Error 中携带的完整请求地址，避免泄露订阅 Token。
func sanitizeFetchError(err error) error {
	if err == nil {
		return nil
	}
	var uerr *url.Error
	if errors.As(err, &uerr) {
		if uerr.Err != nil {
			return sanitizeFetchError(uerr.Err)
		}
		return errors.New("请求失败")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	msg := strings.TrimSpace(redactSubscriptionText(err.Error()))
	if msg == "" {
		msg = "请求失败"
	}
	return errors.New(msg)
}

func sanitizeSubscriptionError(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(redactSubscriptionText(err.Error()))
}

// ParseSubscriptionUserInfo 解析 Subscription-Userinfo 响应头；坏 token、未知字段与负值均忽略。
func ParseSubscriptionUserInfo(header string) *SubscriptionUserInfo {
	header = strings.TrimSpace(header)
	if header == "" {
		return nil
	}
	info := &SubscriptionUserInfo{}
	found := false
	parts := strings.FieldsFunc(header, func(r rune) bool {
		return r == ';' || r == ',' || r == '\n' || r == '\r'
	})
	for _, part := range parts {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed < 0 {
			continue
		}
		switch key {
		case "upload":
			info.Upload = parsed
			found = true
		case "download":
			info.Download = parsed
			found = true
		case "total":
			info.Total = parsed
			found = true
		case "expire":
			info.Expire = parsed
			found = true
		}
	}
	if !found {
		return nil
	}
	return info
}

// FetchSubscription 拉取订阅正文及 Subscription-Userinfo；直连失败且配置了本地混合代理时回退。
func FetchSubscription(ctx context.Context, subURL string, proxyAddress string) (SubscriptionFetchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tryLocalProxy := proxyAddress != ""
	directCtx, cancelDirect := directSubscriptionAttemptContext(ctx, tryLocalProxy)
	body, info, err := fetchURLWithTransport(directCtx, subURL, nil)
	cancelDirect()
	if err == nil {
		return SubscriptionFetchResult{Body: body, UserInfo: info}, nil
	}
	if !tryLocalProxy || ctx.Err() != nil {
		return SubscriptionFetchResult{}, sanitizeFetchError(err)
	}

	parsedProxy, parseErr := url.Parse(proxyAddress)
	if parseErr != nil || parsedProxy.Scheme == "" || parsedProxy.Host == "" {
		return SubscriptionFetchResult{}, sanitizeFetchError(err)
	}
	proxyTransport := &http.Transport{
		Proxy: http.ProxyURL(parsedProxy),
	}
	defer proxyTransport.CloseIdleConnections()
	bodyProxy, infoProxy, proxyErr := fetchURLWithTransport(ctx, subURL, proxyTransport)
	if proxyErr == nil {
		return SubscriptionFetchResult{Body: bodyProxy, UserInfo: infoProxy}, nil
	}
	if ctx.Err() != nil {
		return SubscriptionFetchResult{}, sanitizeFetchError(ctx.Err())
	}
	return SubscriptionFetchResult{}, sanitizeFetchError(err)
}

// directSubscriptionAttemptContext 在允许代理回退时给直连分配有限预算，确保总超时内仍能尝试代理。
func directSubscriptionAttemptContext(ctx context.Context, tryLocalProxy bool) (context.Context, context.CancelFunc) {
	if !tryLocalProxy {
		return ctx, func() {}
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return ctx, func() {}
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return ctx, func() {}
	}
	budget := remaining / 2
	if budget > 6*time.Second {
		budget = 6 * time.Second
	}
	if budget <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, budget)
}

// FetchSubscriptionContent 拉取订阅原始内容；保留旧接口，供简单调用方使用。
func FetchSubscriptionContent(ctx context.Context, subURL string, proxyAddress string) (string, error) {
	result, err := FetchSubscription(ctx, subURL, proxyAddress)
	if err != nil {
		return "", err
	}
	return result.Body, nil
}

func fetchURLWithTransport(ctx context.Context, targetURL string, transport *http.Transport) (string, *SubscriptionUserInfo, error) {
	client := &http.Client{
		Timeout: 15 * time.Second,
	}
	if transport != nil {
		client.Transport = transport
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", nil, errors.New("订阅链接格式无效")
	}
	req.Header.Set("User-Agent", "sing-box/1.15.0 (NekoBox)")

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, sanitizeFetchError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var info *SubscriptionUserInfo
	if parsed := ParseSubscriptionUserInfo(resp.Header.Get("Subscription-Userinfo")); parsed != nil {
		info = parsed
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return "", nil, sanitizeFetchError(err)
	}
	return string(data), info, nil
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
