package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func pingImmediateSuccess() (net.Conn, error) {
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}

func pingAddNodes(t *testing.T, svc *Service, servers ...string) []Node {
	t.Helper()
	nodes := make([]Node, 0, len(servers))
	for i, server := range servers {
		nodes = append(nodes, Node{
			Name:   fmt.Sprintf("ping-node-%d", i),
			Type:   "vless",
			Server: server,
			Port:   443,
		})
	}
	added, _, err := svc.Profiles().AddManualNodes(nodes)
	if err != nil {
		t.Fatalf("AddManualNodes failed: %v", err)
	}
	return added
}

func pingWaitJob(t *testing.T, handler http.Handler, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rec, body := manualRequest(t, handler, "GET", "/api/nodes/ping/jobs/"+id, nil)
		if rec.Code == http.StatusOK {
			if job, ok := body["job"].(map[string]any); ok && job["status"] != pingJobStatusRunning {
				return job
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("ping job %s did not finish in time", id)
	return nil
}

func TestSelectPingTargets(t *testing.T) {
	nodes := []Node{{ID: "a"}, {ID: "b"}}
	targets, err := selectPingTargets(nodes, nil)
	if err != nil || len(targets) != 2 {
		t.Fatalf("expected all nodes, got %d err=%v", len(targets), err)
	}
	targets, err = selectPingTargets(nodes, []string{" b ", "missing", "b"})
	if err != nil || len(targets) != 1 || targets[0].ID != "b" {
		t.Fatalf("expected deduplicated node b, got %+v err=%v", targets, err)
	}
	if _, err := selectPingTargets(nodes, []string{"missing"}); err == nil {
		t.Fatal("expected error when no requested node exists")
	}
	if _, err := selectPingTargets(nodes, []string{" "}); err == nil {
		t.Fatal("expected error for blank node_ids")
	}
	if _, err := selectPingTargets(nil, nil); err == nil {
		t.Fatal("expected error when no nodes exist")
	}
	tooManyIDs := make([]string, maxPingJobNodes+1)
	for i := range tooManyIDs {
		tooManyIDs[i] = fmt.Sprintf("id-%d", i)
	}
	if _, err := selectPingTargets(nodes, tooManyIDs); err == nil {
		t.Fatal("expected error for more than maxPingJobNodes requested ids")
	}
	tooManyNodes := make([]Node, maxPingJobNodes+1)
	for i := range tooManyNodes {
		tooManyNodes[i] = Node{ID: fmt.Sprintf("node-%d", i)}
	}
	if _, err := selectPingTargets(tooManyNodes, nil); err == nil {
		t.Fatal("expected error for more than maxPingJobNodes nodes")
	}
}

func TestProbeNodeLatencyRetriesTimeoutOnce(t *testing.T) {
	var calls int32
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" {
			return nil, fmt.Errorf("unexpected network %s", network)
		}
		if atomic.AddInt32(&calls, 1) == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return pingImmediateSuccess()
	}
	res, got := probeNodeLatency(context.Background(), "demo.test:443", 25*time.Millisecond, dial)
	if !got {
		t.Fatal("expected result after one timeout retry")
	}
	if res.Error != "" || res.LatencyMs <= 0 {
		t.Fatalf("unexpected result %+v", res)
	}
	if calls != 2 {
		t.Fatalf("expected 2 attempts, got %d", calls)
	}
}

func TestProbeNodeLatencyDoesNotRetryNonTimeout(t *testing.T) {
	var calls int32
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		atomic.AddInt32(&calls, 1)
		return nil, errors.New("connection refused")
	}
	res, got := probeNodeLatency(context.Background(), "demo.test:443", time.Second, dial)
	if !got {
		t.Fatal("expected failed result")
	}
	if res.LatencyMs != -1 || !strings.Contains(res.Error, "connection refused") {
		t.Fatalf("unexpected failed result %+v", res)
	}
	if calls != 1 {
		t.Fatalf("expected 1 attempt for non-timeout error, got %d", calls)
	}
}

func TestProbeNodeLatencyStopsAfterTwoTimeoutAttempts(t *testing.T) {
	var calls int32
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		atomic.AddInt32(&calls, 1)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	res, got := probeNodeLatency(context.Background(), "demo.test:443", 10*time.Millisecond, dial)
	if !got {
		t.Fatal("expected failed result after two timeouts")
	}
	if res.LatencyMs != -1 || res.Error == "" {
		t.Fatalf("unexpected timeout result %+v", res)
	}
	if calls != 2 {
		t.Fatalf("expected 2 attempts, got %d", calls)
	}
}

func TestProbeNodeLatencyParentCancelReturnsNoResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dialed := make(chan struct{})
	dial := func(c context.Context, network, address string) (net.Conn, error) {
		close(dialed)
		<-c.Done()
		return nil, c.Err()
	}
	go func() {
		<-dialed
		cancel()
	}()
	if _, got := probeNodeLatency(ctx, "demo.test:443", time.Second, dial); got {
		t.Fatal("expected no result when parent context is cancelled")
	}
}

func TestPingJobsAPICompletesAndPersistsOnce(t *testing.T) {
	svc, handler := manualTestServer(t)
	added := pingAddNodes(t, svc, "fast-a.test", "fast-b.test")

	release := make(chan struct{})
	var dialMu sync.Mutex
	calls := make(map[string]int)
	svc.pingJobs.dialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dialMu.Lock()
		calls[address]++
		dialMu.Unlock()
		select {
		case <-release:
			return pingImmediateSuccess()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var flushCount int32
	originalOnResults := svc.pingJobs.onResults
	svc.pingJobs.onResults = func(results map[string]LatencyResult) {
		atomic.AddInt32(&flushCount, 1)
		originalOnResults(results)
	}

	stateBefore := svc.Profiles().Snapshot()
	configBefore, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	ids := []string{added[0].ID, added[1].ID}

	rec, body := manualRequest(t, handler, "POST", "/api/nodes/ping/jobs", map[string]any{"node_ids": ids})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %v", rec.Code, body)
	}
	job, ok := body["job"].(map[string]any)
	if !ok {
		t.Fatalf("missing job in response: %v", body)
	}
	jobID, _ := job["id"].(string)
	if jobID == "" || !strings.HasPrefix(jobID, "ping_") {
		t.Fatalf("unexpected job id %q", jobID)
	}
	if job["status"] != pingJobStatusRunning || job["total"].(float64) != 2 {
		t.Fatalf("unexpected initial job %v", job)
	}

	rec, body = manualRequest(t, handler, "POST", "/api/nodes/ping/jobs", map[string]any{"node_ids": []string{added[0].ID}})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 while job runs, got %d: %v", rec.Code, body)
	}
	existing, ok := body["job"].(map[string]any)
	if !ok || existing["id"] != jobID {
		t.Fatalf("409 should include the running job, got %v", body)
	}
	close(release)

	job = pingWaitJob(t, handler, jobID)
	if job["status"] != pingJobStatusCompleted {
		t.Fatalf("expected completed, got %v", job)
	}
	if job["done"].(float64) != 2 || job["total"].(float64) != 2 {
		t.Fatalf("unexpected progress %v", job)
	}
	results, ok := job["results"].(map[string]any)
	if !ok || len(results) != 2 {
		t.Fatalf("expected 2 results, got %v", job["results"])
	}
	for _, id := range ids {
		entry, ok := results[id].(map[string]any)
		if !ok {
			t.Fatalf("missing result for %s: %v", id, results)
		}
		if entry["latency_ms"].(float64) <= 0 {
			t.Fatalf("unexpected latency for %s: %v", id, entry)
		}
		if _, hasError := entry["error"]; hasError {
			t.Fatalf("unexpected error for %s: %v", id, entry)
		}
	}
	if got := atomic.LoadInt32(&flushCount); got != 1 {
		t.Fatalf("expected results persisted exactly once, got %d flushes", got)
	}

	stateAfter := svc.Profiles().Snapshot()
	if stateAfter.SelectedNodeID != stateBefore.SelectedNodeID || stateAfter.Mode != stateBefore.Mode {
		t.Fatalf("ping job must not change selection/mode: before=%+v after=%+v", stateBefore, stateAfter)
	}
	for _, n := range stateAfter.Nodes {
		if n.LatencyMs <= 0 || n.LatencyError != "" {
			t.Fatalf("node %s latency not persisted: %+v", n.ID, n)
		}
	}
	configAfter, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	if configAfter != configBefore {
		t.Fatal("ping job must not rebuild or rewrite config")
	}
	if svc.IsRunning() {
		t.Fatal("ping job must not start the core")
	}
}

func TestPingJobsAPICancelKeepsUnfinishedUntouched(t *testing.T) {
	svc, handler := manualTestServer(t)
	added := pingAddNodes(t, svc, "fast.test", "slow.test")
	svc.pingJobs.concurrency = 1
	svc.pingJobs.attemptTimeout = 5 * time.Second
	svc.pingJobs.hardTimeout = 30 * time.Second

	slowDialed := make(chan struct{}, 1)
	svc.pingJobs.dialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "fast.test:443" {
			return pingImmediateSuccess()
		}
		select {
		case slowDialed <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}

	stateBefore := svc.Profiles().Snapshot()
	configBefore, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	rec, body := manualRequest(t, handler, "POST", "/api/nodes/ping/jobs", map[string]any{
		"node_ids": []string{added[0].ID, added[1].ID},
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %v", rec.Code, body)
	}
	jobID := body["job"].(map[string]any)["id"].(string)
	select {
	case <-slowDialed:
	case <-time.After(2 * time.Second):
		t.Fatal("second node was never dialed")
	}

	rec, body = manualRequest(t, handler, "POST", "/api/nodes/ping/jobs/"+jobID+"/cancel", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected cancel 200, got %d: %v", rec.Code, body)
	}
	job := body["job"].(map[string]any)
	if job["status"] != pingJobStatusCancelled {
		t.Fatalf("expected cancelled, got %v", job)
	}
	if job["done"].(float64) != 1 || job["total"].(float64) != 2 {
		t.Fatalf("unexpected progress after cancel %v", job)
	}
	results := job["results"].(map[string]any)
	if len(results) != 1 {
		t.Fatalf("cancelled job should keep only completed result, got %v", results)
	}
	if _, ok := results[added[0].ID]; !ok {
		t.Fatalf("missing fast result: %v", results)
	}
	if _, ok := results[added[1].ID]; ok {
		t.Fatalf("unfinished node must not get a result: %v", results)
	}

	// 已完成任务再次取消仍返回同一快照。
	rec, body = manualRequest(t, handler, "POST", "/api/nodes/ping/jobs/"+jobID+"/cancel", nil)
	if rec.Code != http.StatusOK || body["job"].(map[string]any)["status"] != pingJobStatusCancelled {
		t.Fatalf("second cancel should return cancelled snapshot, got %d %v", rec.Code, body)
	}

	stateAfter := svc.Profiles().Snapshot()
	if stateAfter.SelectedNodeID != stateBefore.SelectedNodeID || stateAfter.Mode != stateBefore.Mode {
		t.Fatal("ping job must not change selection/mode")
	}
	byID := make(map[string]Node)
	for _, n := range stateAfter.Nodes {
		byID[n.ID] = n
	}
	if n := byID[added[0].ID]; n.LatencyMs <= 0 || n.LatencyError != "" {
		t.Fatalf("completed node latency not persisted: %+v", n)
	}
	if n := byID[added[1].ID]; n.LatencyMs != 0 || n.LatencyError != "" {
		t.Fatalf("cancelled node must remain unmeasured: %+v", n)
	}
	configAfter, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	if configAfter != configBefore {
		t.Fatal("cancel must not rewrite config")
	}
}

func TestPingJobsAPITimeoutLeavesNodesUnmeasured(t *testing.T) {
	svc, handler := manualTestServer(t)
	added := pingAddNodes(t, svc, "slow-a.test", "slow-b.test")
	svc.pingJobs.concurrency = 1
	svc.pingJobs.attemptTimeout = 2 * time.Second
	svc.pingJobs.hardTimeout = 40 * time.Millisecond

	var flushCount int32
	originalOnResults := svc.pingJobs.onResults
	svc.pingJobs.onResults = func(results map[string]LatencyResult) {
		atomic.AddInt32(&flushCount, 1)
		originalOnResults(results)
	}
	svc.pingJobs.dialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}

	rec, body := manualRequest(t, handler, "POST", "/api/nodes/ping/jobs", map[string]any{
		"node_ids": []string{added[0].ID, added[1].ID},
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %v", rec.Code, body)
	}
	jobID := body["job"].(map[string]any)["id"].(string)
	job := pingWaitJob(t, handler, jobID)
	if job["status"] != pingJobStatusTimeout {
		t.Fatalf("expected timeout, got %v", job)
	}
	if job["done"].(float64) != 0 || len(job["results"].(map[string]any)) != 0 {
		t.Fatalf("timed out job must not record failed attempts, got %v", job)
	}
	if got := atomic.LoadInt32(&flushCount); got != 0 {
		t.Fatalf("timed out job with no completed probes must not flush, got %d", got)
	}
	for _, n := range svc.Profiles().Snapshot().Nodes {
		if n.LatencyMs != 0 || n.LatencyError != "" {
			t.Fatalf("timed out node must remain unmeasured: %+v", n)
		}
	}
}

func TestPingJobsAPIExpiryAndNotFound(t *testing.T) {
	svc, handler := manualTestServer(t)
	added := pingAddNodes(t, svc, "fast.test")
	svc.pingJobs.retention = 40 * time.Millisecond
	svc.pingJobs.dialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return pingImmediateSuccess()
	}

	rec, body := manualRequest(t, handler, "POST", "/api/nodes/ping/jobs", map[string]any{
		"node_ids": []string{added[0].ID},
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %v", rec.Code, body)
	}
	jobID := body["job"].(map[string]any)["id"].(string)
	if job := pingWaitJob(t, handler, jobID); job["status"] != pingJobStatusCompleted {
		t.Fatalf("expected completed, got %v", job)
	}

	time.Sleep(120 * time.Millisecond)
	if rec, _ := manualRequest(t, handler, "GET", "/api/nodes/ping/jobs/"+jobID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected expired job 404, got %d", rec.Code)
	}
	if rec, _ := manualRequest(t, handler, "POST", "/api/nodes/ping/jobs/"+jobID+"/cancel", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected expired cancel 404, got %d", rec.Code)
	}
	if rec, _ := manualRequest(t, handler, "GET", "/api/nodes/ping/jobs/unknown", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected unknown job 404, got %d", rec.Code)
	}
}

func TestPingJobsAPIValidationErrors(t *testing.T) {
	_, handler := manualTestServer(t)
	rec, body := manualRequest(t, handler, "POST", "/api/nodes/ping/jobs", map[string]any{})
	if rec.Code != http.StatusBadRequest || body["error"] == nil {
		t.Fatalf("expected 400 for empty node list, got %d %v", rec.Code, body)
	}
	rec, body = manualRequest(t, handler, "POST", "/api/nodes/ping/jobs", map[string]any{
		"node_ids": []string{"missing"},
	})
	if rec.Code != http.StatusBadRequest || body["error"] == nil {
		t.Fatalf("expected 400 for unknown node_ids, got %d %v", rec.Code, body)
	}
}

func TestPingJobManagerConcurrencyLimit(t *testing.T) {
	m := newPingJobManager(nil)
	m.concurrency = 6
	m.attemptTimeout = time.Second
	m.hardTimeout = 5 * time.Second

	var active int32
	var maxActive int32
	m.dialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		current := atomic.AddInt32(&active, 1)
		for {
			old := atomic.LoadInt32(&maxActive)
			if current <= old || atomic.CompareAndSwapInt32(&maxActive, old, current) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		atomic.AddInt32(&active, -1)
		return pingImmediateSuccess()
	}

	targets := make([]Node, 24)
	for i := range targets {
		targets[i] = Node{ID: fmt.Sprintf("node-%d", i), Server: fmt.Sprintf("server-%d.test", i), Port: 443}
	}
	job, conflict := m.Start(targets)
	if conflict {
		t.Fatal("unexpected conflict on first start")
	}
	deadline := time.Now().Add(3 * time.Second)
	var snapshot *PingJob
	for time.Now().Before(deadline) {
		var ok bool
		snapshot, ok = m.Get(job.ID)
		if ok && snapshot.Status != pingJobStatusRunning {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if snapshot == nil || snapshot.Status != pingJobStatusCompleted {
		t.Fatalf("job did not complete: %+v", snapshot)
	}
	if snapshot.Done != 24 || len(snapshot.Results) != 24 {
		t.Fatalf("expected 24 results, got %+v", snapshot)
	}
	if peak := atomic.LoadInt32(&maxActive); peak > 6 || peak < 2 {
		t.Fatalf("expected bounded concurrency (2..6), got %d", peak)
	}
}
