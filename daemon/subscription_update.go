package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	subscriptionUpdateMaxConcurrency = 3
	subscriptionUpdateFetchTimeout   = 12 * time.Second
	subscriptionUpdateBatchTimeout   = 50 * time.Second

	subscriptionRuntimeRestartWarning = "核心运行中，订阅更新不会自动重启；选中节点配置将在重启或手动切换节点后生效"
	subscriptionStaleUpdateMessage    = "订阅在更新期间已被修改或删除，已忽略本次结果"
)

// subscriptionUpdateResult 是单条订阅更新结果；Subscription/State 仅内部使用不序列化。
type subscriptionUpdateResult struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	OK               bool         `json:"ok"`
	NodeCount        int          `json:"node_count"`
	SelectionChanged bool         `json:"selection_changed"`
	Warning          string       `json:"warning"`
	Error            string       `json:"error"`
	Subscription     Subscription `json:"-"`
	State            ProfileState `json:"-"`
}

type subscriptionUpdateFlight struct {
	url    string
	done   chan struct{}
	result subscriptionUpdateResult
}

func isSubscriptionStaleError(err error) bool {
	return errors.Is(err, errSubscriptionChanged) || errors.Is(err, errSubscriptionNotFound)
}

func safeSubscriptionLabel(name string) string {
	name = strings.TrimSpace(redactSubscriptionText(name))
	if name == "" {
		return "未命名订阅"
	}
	return name
}

func sanitizeSubscriptionUpdateMessage(err error) string {
	if err == nil {
		return "订阅更新失败"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "订阅更新超时"
	}
	if errors.Is(err, context.Canceled) {
		return "订阅更新已取消"
	}
	msg := sanitizeSubscriptionError(err)
	if msg == "" {
		return "订阅更新失败"
	}
	return msg
}

func staleSubscriptionUpdateResult(sub Subscription) subscriptionUpdateResult {
	return subscriptionUpdateResult{
		ID:    sub.ID,
		Name:  sub.Name,
		Error: subscriptionStaleUpdateMessage,
	}
}

func subscriptionUpdateInterruptedResult(sub Subscription, err error) (subscriptionUpdateResult, error) {
	msg := "订阅更新已取消"
	if errors.Is(err, context.DeadlineExceeded) {
		msg = "订阅更新超时"
	}
	res := subscriptionUpdateResult{ID: sub.ID, Name: sub.Name, Error: msg}
	return res, errors.New(msg)
}

func joinSubscriptionWarnings(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, "；")
}

// UpdateSubscription 更新单个订阅。同一订阅 ID 的并发调用共享一次在途拉取，避免重复请求与写入竞争。
func (s *Service) UpdateSubscription(ctx context.Context, requested Subscription) (subscriptionUpdateResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(requested.ID) == "" {
		res := subscriptionUpdateResult{ID: requested.ID, Name: requested.Name, Error: "订阅不存在或已删除"}
		return res, errors.New(res.Error)
	}

	for {
		if err := ctx.Err(); err != nil {
			return subscriptionUpdateInterruptedResult(requested, err)
		}

		s.subUpdMu.Lock()
		if existing := s.subUpdInFlight[requested.ID]; existing != nil {
			if existing.url == requested.URL {
				s.subUpdMu.Unlock()
				return s.waitSubscriptionFlight(ctx, requested, existing)
			}
			// 订阅地址在更新期间发生变化：等待旧任务收尾后重新读取当前订阅。
			s.subUpdMu.Unlock()
			select {
			case <-existing.done:
				continue
			case <-ctx.Done():
				return subscriptionUpdateInterruptedResult(requested, ctx.Err())
			}
		}

		current, err := s.profiles.GetSubscription(requested.ID)
		if err != nil {
			s.subUpdMu.Unlock()
			msg := "订阅不存在或已删除"
			res := subscriptionUpdateResult{ID: requested.ID, Name: requested.Name, Error: msg}
			return res, errors.New(msg)
		}
		flight := &subscriptionUpdateFlight{url: current.URL, done: make(chan struct{})}
		if s.subUpdInFlight == nil {
			s.subUpdInFlight = make(map[string]*subscriptionUpdateFlight)
		}
		s.subUpdInFlight[current.ID] = flight
		s.subUpdMu.Unlock()

		go s.runSubscriptionUpdateFlight(current, flight)
		return s.waitSubscriptionFlight(ctx, current, flight)
	}
}

func (s *Service) waitSubscriptionFlight(ctx context.Context, sub Subscription, flight *subscriptionUpdateFlight) (subscriptionUpdateResult, error) {
	select {
	case <-flight.done:
		res := flight.result
		if res.OK {
			return res, nil
		}
		if res.Error == "" {
			res.Error = "订阅更新失败"
		}
		return res, errors.New(res.Error)
	case <-ctx.Done():
		return subscriptionUpdateInterruptedResult(sub, ctx.Err())
	}
}

func (s *Service) runSubscriptionUpdateFlight(sub Subscription, flight *subscriptionUpdateFlight) {
	res := s.runSubscriptionUpdate(sub)
	s.subUpdMu.Lock()
	flight.result = res
	if s.subUpdInFlight != nil && s.subUpdInFlight[sub.ID] == flight {
		delete(s.subUpdInFlight, sub.ID)
	}
	s.subUpdMu.Unlock()
	close(flight.done)
}

func (s *Service) runSubscriptionUpdate(sub Subscription) subscriptionUpdateResult {
	fetchCtx, cancel := context.WithTimeout(context.Background(), subscriptionUpdateFetchTimeout)
	defer cancel()

	fetched, err := FetchSubscription(fetchCtx, sub.URL, s.localProxyURLForFetch())
	if err != nil {
		return s.recordSubscriptionFailure(sub, "fetch", sanitizeSubscriptionUpdateMessage(err))
	}

	parsed, err := ParseImportContent(fetched.Body)
	if err != nil {
		return s.recordSubscriptionPostFetchFailure(sub, "parse", err, fetched.UserInfo)
	}
	valid, err := s.ValidateNodes(parsed)
	if err != nil {
		return s.recordSubscriptionPostFetchFailure(sub, "validation", err, fetched.UserInfo)
	}
	return s.applySubscriptionFetchedNodes(sub, valid, fetched.UserInfo)
}

// recordSubscriptionPostFetchFailure 在 HTTP 已成功但解析/校验失败时先条件保存本次 userinfo，再记录错误。
func (s *Service) recordSubscriptionPostFetchFailure(sub Subscription, stage string, cause error, info *SubscriptionUserInfo) subscriptionUpdateResult {
	if err := s.profiles.UpdateSubscriptionUserInfo(sub.ID, sub.URL, info); err != nil {
		if isSubscriptionStaleError(err) {
			s.Logs().AppendSystem("info", fmt.Sprintf("subscription %s %s result ignored because subscription changed", safeSubscriptionLabel(sub.Name), stage))
			return staleSubscriptionUpdateResult(sub)
		}
		s.Logs().AppendSystem("warning", fmt.Sprintf("subscription %s userinfo save failed: %s", safeSubscriptionLabel(sub.Name), sanitizeSubscriptionError(err)))
	}
	return s.recordSubscriptionFailure(sub, stage, sanitizeSubscriptionUpdateMessage(cause))
}

func (s *Service) recordSubscriptionFailure(sub Subscription, stage, message string) subscriptionUpdateResult {
	markErr := s.profiles.MarkSubscriptionErrorIfCurrent(sub.ID, sub.URL, message)
	if isSubscriptionStaleError(markErr) {
		s.Logs().AppendSystem("info", fmt.Sprintf("subscription %s %s result ignored because subscription changed", safeSubscriptionLabel(sub.Name), stage))
		return staleSubscriptionUpdateResult(sub)
	}
	if markErr != nil {
		s.Logs().AppendSystem("warning", fmt.Sprintf("subscription %s error status save failed: %s", safeSubscriptionLabel(sub.Name), sanitizeSubscriptionError(markErr)))
	}
	s.Logs().AppendSystem("error", fmt.Sprintf("subscription %s %s failed: %s", safeSubscriptionLabel(sub.Name), stage, message))
	return subscriptionUpdateResult{ID: sub.ID, Name: sub.Name, Error: message}
}

func (s *Service) applySubscriptionFetchedNodes(sub Subscription, valid []Node, info *SubscriptionUserInfo) subscriptionUpdateResult {
	applied, err := s.profiles.ApplySubscriptionUpdate(sub.ID, sub.URL, valid, info)
	if err != nil {
		if isSubscriptionStaleError(err) {
			s.Logs().AppendSystem("info", fmt.Sprintf("subscription %s update result ignored because subscription changed", safeSubscriptionLabel(sub.Name)))
			return staleSubscriptionUpdateResult(sub)
		}
		msg := "保存订阅更新失败：" + sanitizeSubscriptionUpdateMessage(err)
		s.Logs().AppendSystem("error", fmt.Sprintf("subscription %s apply failed: %s", safeSubscriptionLabel(sub.Name), sanitizeSubscriptionUpdateMessage(err)))
		return subscriptionUpdateResult{ID: sub.ID, Name: sub.Name, Error: msg}
	}

	result := subscriptionUpdateResult{
		ID:               applied.Subscription.ID,
		Name:             applied.Subscription.Name,
		OK:               true,
		NodeCount:        len(valid),
		SelectionChanged: applied.SelectionChanged,
		Warning:          applied.Warning,
		Subscription:     applied.Subscription,
		State:            applied.State,
	}
	if applied.SelectionTouched && s.IsRunning() {
		result.Warning = joinSubscriptionWarnings(result.Warning, subscriptionRuntimeRestartWarning)
	}
	s.Logs().AppendSystem("info", fmt.Sprintf("subscription %s updated (%d nodes)", safeSubscriptionLabel(result.Name), len(valid)))
	return result
}

// UpdateAllSubscriptions 并发更新全部订阅（最多 3 个并发，整批 50 秒预算），按输入顺序返回逐条结果。
func (s *Service) UpdateAllSubscriptions(ctx context.Context, subs []Subscription) []subscriptionUpdateResult {
	results := make([]subscriptionUpdateResult, len(subs))
	if len(subs) == 0 {
		return results
	}
	if ctx == nil {
		ctx = context.Background()
	}
	batchCtx, cancel := context.WithTimeout(ctx, subscriptionUpdateBatchTimeout)
	defer cancel()

	sem := make(chan struct{}, subscriptionUpdateMaxConcurrency)
	var wg sync.WaitGroup
	for i := range subs {
		sub := subs[i]
		wg.Add(1)
		go func(idx int, sub Subscription) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-batchCtx.Done():
				results[idx], _ = subscriptionUpdateInterruptedResult(sub, batchCtx.Err())
				return
			}
			defer func() { <-sem }()
			res, _ := s.UpdateSubscription(batchCtx, sub)
			if res.ID == "" {
				res.ID = sub.ID
			}
			if res.Name == "" {
				res.Name = sub.Name
			}
			results[idx] = res
		}(i, sub)
	}
	wg.Wait()
	return results
}
