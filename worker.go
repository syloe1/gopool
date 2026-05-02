package gopool

import (
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/bytedance/gopkg/util/logger"
)

var workerPool sync.Pool

func init() {
	workerPool.New = newWorker
}

type worker struct {
	pool *pool
}

func newWorker() interface{} {
	return &worker{}
}

func (w *worker) run() {
	go func() { //启动一个原生协程（真正干活的）
		for { // 死循环：不断拿任务、执行任务
			var t *task
			// 1. 加锁，从任务链表里拿一个任务
			w.pool.taskLock.Lock()
			if w.pool.taskHead != nil {
				t = w.pool.taskHead                    // 拿头结点
				w.pool.taskHead = w.pool.taskHead.next // 链表后移
				atomic.AddInt32(&w.pool.taskCount, -1)
			}
			// 2. 如果没拿到任务 → 退出、关闭、回收
			if t == nil {
				w.close()
				w.pool.taskLock.Unlock()
				w.Recycle()
				return
			}
			w.pool.taskLock.Unlock()
			func() {
				// 捕获任务中的 panic，不会让整个协程池崩溃
				defer func() {
					if r := recover(); r != nil {
						if w.pool.panicHandler != nil {
							w.pool.panicHandler(t.ctx, r)
						} else {
							msg := fmt.Sprintf("GOPOOL: panic in pool: %s: %v: %s", w.pool.name, r, debug.Stack())
							logger.CtxErrorf(t.ctx, msg)
						}
					}
				}()
				t.f() // 执行用户提交的任务！
			}()
			t.Recycle()
		}
	}()
}

// 关闭 worker（工作协程数 -1）
func (w *worker) close() {
	w.pool.decWorkerCount()
}
func (w *worker) zero() {
	w.pool = nil
}
func (w *worker) Recycle() {
	w.zero()
	// 回收进对象池
	workerPool.Put(w)
}
