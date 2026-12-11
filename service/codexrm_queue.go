package service

import (
	"context"
	"strings"
	"time"
)

type codexTurn struct {
	threadID string
	turnID   string
	done     <-chan struct{}
}

type codexJob struct {
	op  string
	run func(active *codexTurn, started func(threadID, turnID string))
}

func (r *codexRuntime) enqueueSession(scope string, group bool, job codexJob) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	queue := r.sessionQueues[scope]
	if queue != nil && !group && job.op != "codex" {
		if job.op == "new" {
			return "当前有任务在执行，请先发送 /stop。"
		}
		return "当前有任务在执行，可发送 /status 查询或 /stop 停止。"
	}
	if queue == nil {
		if len(r.sessionQueues) >= 100 {
			return "同时处理的会话过多，请稍后重试。"
		}
		if r.sessionQueues == nil {
			r.sessionQueues = make(map[string]chan codexJob)
		}
		queue = make(chan codexJob, 16)
		r.sessionQueues[scope] = queue
		go r.runSessionQueue(scope, queue)
	}
	select {
	case queue <- job:
		return ""
	default:
		return "会话待处理消息已满，请稍后重试。"
	}
}

func (r *codexRuntime) runSessionQueue(scope string, queue <-chan codexJob) {
	var active *codexTurn
	for {
		var job codexJob
		if active == nil {
			r.mu.Lock()
			if len(queue) == 0 {
				delete(r.sessionQueues, scope)
				r.mu.Unlock()
				return
			}
			r.mu.Unlock()
			job = <-queue
		} else {
			select {
			case <-active.done:
				active = nil
				continue
			case job = <-queue:
			}
		}
		if job.op != "codex" {
			if active != nil {
				<-active.done
				active = nil
			}
			job.run(nil, nil)
			continue
		}
		// Serialize submissions, but let follow-ups through as soon as the
		// primary request has a turn ID and starts waiting for its answer.
		submitted := make(chan *codexTurn, 1)
		done := make(chan struct{})
		go func(current *codexTurn) {
			defer close(submitted)
			defer close(done)
			job.run(current, func(threadID, turnID string) {
				submitted <- &codexTurn{threadID: threadID, turnID: turnID, done: done}
			})
		}(active)
		if next := <-submitted; next != nil {
			active = next
		}
	}
}

func (r *codexRuntime) steerCodex(wxid string, active *codexTurn, input []any, record *codexRecordFile) (bool, error) {
	select {
	case <-active.done:
		return false, nil
	default:
	}
	relay, err := r.prepareRelay()
	if err != nil {
		return false, err
	}
	params := robotActorParams(wxid, map[string]any{
		"threadId": active.threadID, "expectedTurnId": active.turnID, "input": input,
	})
	if record != nil {
		params["wxRecord"] = record
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	_, err = relay.Call(ctx, "turn/steer", params)
	if err != nil && steerRejected(err.Error(), active.threadID) {
		return false, nil
	}
	return err == nil, err
}

// Retry as a new turn only when the previous request was explicitly rejected.
// On transport timeouts the update may already have reached Codex.
func steerRejected(message, threadID string) bool {
	switch message {
	case "method not allowed", "no active turn to steer", "active turn does not match expectedTurnId",
		"cannot steer a review turn", "cannot steer a compact turn", "thread is not loaded; resume it first",
		"thread not loaded: " + threadID:
		return true
	default:
		return strings.HasPrefix(message, "expected active turn id `")
	}
}
