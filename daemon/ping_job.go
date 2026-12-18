package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxPingJobNodes           = 300
	pingJobDefaultConcurrency = 6
	pingJobAttemptTimeout     = 3 * time.Second
	pingJobHardTimeout        = 180 * time.Second
	pingJobRetention          = 5 * time.Minute

	pingJobStatusRunning   = "running"
	pingJobStatusCompleted = "completed"
	pingJobStatusCancelled = "cancelled"
	pingJobStatusTimeout   = "timeout"
)

// PingJob 是对外暴露的异步测速任务快照，不包含节点密钥或完整出站配置。
type PingJob struct {
	ID         string                   `json:"id"`
	Status     string                   `json:"status"`
	Total      int                      `json:"total"`
	Done       int                      `json:"done"`
	Results    map[string]LatencyResult `json:"results"`
	StartedAt  int64                    `json:"started_at"`
	FinishedAt int64                    `json:"finished_at,omitempty"`
}

type pingJobRecord struct {
	PingJob
	cancel          context.CancelFunc
	cancelRequested bool
	finished        chan struct{}
}

func (j *pingJobRecord) snapshotLocked() PingJob {
	results := make(map[string]LatencyResult, len(j.Results))
	for id, res := range j.Results {
		results[id] = res
	}
	out := j.PingJob
	out.Results = results
	return out
}

type pingDialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// pingJobManager 负责内存中的异步测速任务：全局串行（同一时间仅一个运行任务）、
// 限制并发、硬超时保护，并在任务结束或取消时仅写回一次已完成的结果。
type pingJobManager struct {
	mu             sync.Mutex
	jobs           map[string]*pingJobRecord
	activeJobID    string
	onResults      func(map[string]LatencyResult)
	dialContext    pingDialFunc
	concurrency    int
	attemptTimeout time.Duration
	hardTimeout    time.Duration
	retention      time.Duration
	now            func() time.Time
}

func newPingJobManager(onResults func(map[string]LatencyResult)) *pingJobManager {
	dialer := &net.Dialer{Timeout: pingJobAttemptTimeout}
	return &pingJobManager{
		jobs:           make(map[string]*pingJobRecord),
		onResults:      onResults,
		dialContext:    dialer.DialContext,
		concurrency:    pingJobDefaultConcurrency,
		attemptTimeout: pingJobAttemptTimeout,
		hardTimeout:    pingJobHardTimeout,
		retention:      pingJobRetention,
		now:            time.Now,
	}
}

// SetConcurrency 线程安全地更新后续测速任务使用的并发数。
func (m *pingJobManager) SetConcurrency(n int) {
	m.mu.Lock()
	m.concurrency = n
	m.mu.Unlock()
}

func (m *pingJobManager) currentConcurrency() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.concurrency
}

// selectPingTargets 解析请求中的节点 ID；未指定时表示全部节点。仅测试当前存在的节点，
// 并限制单次任务最多 300 个节点，避免占满文件描述符或长时间运行。
func selectPingTargets(nodes []Node, requested []string) ([]Node, error) {
	if len(requested) == 0 {
		if len(nodes) == 0 {
			return nil, errors.New("没有可测速的节点")
		}
		if len(nodes) > maxPingJobNodes {
			return nil, fmt.Errorf("一次最多测速 %d 个节点", maxPingJobNodes)
		}
		return append([]Node(nil), nodes...), nil
	}

	wanted := make(map[string]struct{}, len(requested))
	for _, id := range requested {
		id = strings.TrimSpace(id)
		if id != "" {
			wanted[id] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return nil, errors.New("node_ids 不能为空")
	}
	if len(wanted) > maxPingJobNodes {
		return nil, fmt.Errorf("一次最多测速 %d 个节点", maxPingJobNodes)
	}
	targets := make([]Node, 0, len(wanted))
	for _, n := range nodes {
		if _, ok := wanted[n.ID]; ok {
			targets = append(targets, n)
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("未找到可测速的节点")
	}
	return targets, nil
}

func (m *pingJobManager) cleanupLocked() {
	now := m.now()
	for id, job := range m.jobs {
		if job.Status == pingJobStatusRunning {
			continue
		}
		if now.Sub(time.UnixMilli(job.FinishedAt)) > m.retention {
			delete(m.jobs, id)
		}
	}
}

// Start 启动一个异步测速任务。若已有任务运行中，返回已有任务快照与 conflict=true，
// 调用方应返回 409 并让客户端接管该任务。
func (m *pingJobManager) Start(targets []Node) (*PingJob, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupLocked()
	if m.activeJobID != "" {
		if active, ok := m.jobs[m.activeJobID]; ok && active.Status == pingJobStatusRunning {
			snap := active.snapshotLocked()
			return &snap, true
		}
		m.activeJobID = ""
	}

	id := newID("ping")
	for m.jobs[id] != nil {
		id = newID("ping")
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.hardTimeout)
	job := &pingJobRecord{
		PingJob: PingJob{
			ID:        id,
			Status:    pingJobStatusRunning,
			Total:     len(targets),
			Results:   make(map[string]LatencyResult, len(targets)),
			StartedAt: m.now().UnixMilli(),
		},
		cancel:   cancel,
		finished: make(chan struct{}),
	}
	m.jobs[id] = job
	m.activeJobID = id
	snap := job.snapshotLocked()
	targetCopy := append([]Node(nil), targets...)
	go m.run(job, ctx, targetCopy)
	return &snap, false
}

// Get 返回任务快照；已完成任务保留 5 分钟，过期后返回 false。
func (m *pingJobManager) Get(id string) (*PingJob, bool) {
	if id == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupLocked()
	job, ok := m.jobs[id]
	if !ok {
		return nil, false
	}
	snap := job.snapshotLocked()
	return &snap, true
}

// Cancel 取消运行中的任务并等待其收尾（写回已完成结果后返回）；已完成任务直接返回快照。
func (m *pingJobManager) Cancel(id string) (*PingJob, bool) {
	if id == "" {
		return nil, false
	}
	m.mu.Lock()
	m.cleanupLocked()
	job, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return nil, false
	}
	if job.Status == pingJobStatusRunning {
		job.cancelRequested = true
		if job.cancel != nil {
			job.cancel()
		}
		done := job.finished
		m.mu.Unlock()
		<-done
		m.mu.Lock()
		snap := job.snapshotLocked()
		m.mu.Unlock()
		return &snap, true
	}
	snap := job.snapshotLocked()
	m.mu.Unlock()
	return &snap, true
}

func (m *pingJobManager) run(job *pingJobRecord, ctx context.Context, targets []Node) {
	defer job.cancel()

	workers := m.currentConcurrency()
	if workers < 1 {
		workers = 1
	}
	if workers > len(targets) {
		workers = len(targets)
	}
	if workers < 1 {
		workers = 1
	}

	targetCh := make(chan Node)
	var feedWG sync.WaitGroup
	feedWG.Add(1)
	go func() {
		defer feedWG.Done()
		defer close(targetCh)
		for _, node := range targets {
			select {
			case <-ctx.Done():
				return
			case targetCh <- node:
			}
		}
	}()

	var workersWG sync.WaitGroup
	for i := 0; i < workers; i++ {
		workersWG.Add(1)
		go func() {
			defer workersWG.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case node, ok := <-targetCh:
					if !ok {
						return
					}
					address := net.JoinHostPort(node.Server, strconv.Itoa(node.Port))
					res, got := probeNodeLatency(ctx, address, m.attemptTimeout, m.dialContext)
					if !got {
						continue
					}
					m.mu.Lock()
					if job.Status == pingJobStatusRunning {
						job.Results[node.ID] = res
						job.Done++
					}
					m.mu.Unlock()
				}
			}
		}()
	}

	workersWG.Wait()
	feedWG.Wait()

	m.mu.Lock()
	results := make(map[string]LatencyResult, len(job.Results))
	for id, res := range job.Results {
		results[id] = res
	}
	m.mu.Unlock()

	// 写回持久化必须在任务对外显示完成之前执行，确保客户端看到 completed 后拉取的节点延迟已更新。
	if len(results) > 0 && m.onResults != nil {
		m.onResults(results)
	}

	m.mu.Lock()
	if job.Done >= job.Total {
		job.Status = pingJobStatusCompleted
	} else if job.cancelRequested {
		job.Status = pingJobStatusCancelled
	} else if ctx.Err() == context.DeadlineExceeded {
		job.Status = pingJobStatusTimeout
	} else {
		job.Status = pingJobStatusCancelled
	}
	job.FinishedAt = m.now().UnixMilli()
	if m.activeJobID == job.ID {
		m.activeJobID = ""
	}
	close(job.finished)
	m.mu.Unlock()
}

// probeNodeLatency 对单个节点做 TCP 握手测速。仅当单次尝试超时时重试一次；
// 任务取消或硬超时导致的中断返回 got=false，不写入失败结果。
func probeNodeLatency(ctx context.Context, address string, attemptTimeout time.Duration, dial pingDialFunc) (LatencyResult, bool) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return LatencyResult{}, false
		}
		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		start := time.Now()
		conn, err := dial(attemptCtx, "tcp", address)
		elapsed := int(time.Since(start).Milliseconds())
		if elapsed <= 0 {
			elapsed = 1
		}
		attemptTimedOut := false
		if err != nil {
			attemptTimedOut = attemptCtx.Err() == context.DeadlineExceeded || isNetTimeout(err)
		}
		cancel()

		if err == nil {
			if conn != nil {
				_ = conn.Close()
			}
			return LatencyResult{LatencyMs: elapsed}, true
		}
		if ctx.Err() != nil {
			return LatencyResult{}, false
		}
		lastErr = err
		if !attemptTimedOut || attempt == 1 {
			return LatencyResult{LatencyMs: -1, Error: lastErr.Error()}, true
		}
	}
	return LatencyResult{LatencyMs: -1, Error: lastErr.Error()}, true
}

func isNetTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// StartPingJob 启动后台测速任务。
func (s *Service) StartPingJob(targets []Node) (*PingJob, bool) {
	return s.pingJobs.Start(targets)
}

// PingJobByID 查询测速任务快照。
func (s *Service) PingJobByID(id string) (*PingJob, bool) {
	return s.pingJobs.Get(id)
}

// CancelPingJob 取消测速任务并等待结果写回。
func (s *Service) CancelPingJob(id string) (*PingJob, bool) {
	return s.pingJobs.Cancel(id)
}
