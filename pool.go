package gopool

import (
	"context"
	"sync"
	"sync/atomic"
)

// 接口等于规矩
// ：一个协程池必须实现这些功能。
type Pool interface {
	Name() string     // 池子名字
	SetCap(cap int32) // 设置最大协程数

	Go(f func())                                          // 提交一个任务
	CtxGo(ctx context.Context, f func())                  // 带上下文提交任务
	SetPanicHandler(f func(context.Context, interface{})) // 崩溃处理
	WorkerCount() int32                                   // 获取当前运行的 worker 数量
}

var taskPool sync.Pool // 全局对象池，复用 task 结构体
// 4. 初始化：给对象池设置“新建函数”
func init() {
	taskPool.New = newTask // 没有对象时，新建一个
}

type task struct {
	ctx context.Context // 上下文
	f   func()          // 要执行的函数

	next *task // 链表下一个节点
}

// 3. 对象池没有空闲对象时，调用这个函数新建一个 task
func newTask() interface{} {
	return &task{}
}

// 清空数据，准备回收
func (t *task) zero() {
	t.ctx = nil
	t.f = nil
	t.next = nil
}

// 回收进对象池
func (t *task) Recycle() {
	t.zero()
	taskPool.Put(t) // 放回池子
}

// taskList（任务链表结构）
type taskList struct {
	sync.Mutex
	taskHead *task
	taskTail *task
}

// pool 结构体（协程池本体）
type pool struct {
	name string // 池子名字
	cap  int32  // 最大 worker 数量（上限）

	config *Config // 扩容阈值配置

	taskHead  *task      // 任务队列头
	taskTail  *task      // 任务队列尾
	taskLock  sync.Mutex // 保护任务队列的锁
	taskCount int32      // 任务数量

	workerCount int32 // 当前正在运行的 worker 数量

	panicHandler func(context.Context, interface{}) // 崩溃处理函数
}

// 就是创建一个协程池实例。
func NewPool(name string, cap int32, config *Config) Pool {
	p := &pool{
		name:   name,
		cap:    cap,
		config: config,
	}
	return p
}
func (p *pool) Name() string {
	return p.name
}

func (p *pool) SetCap(cap int32) {
	//p.cap = cap
	atomic.StoreInt32(&p.cap, cap)
}

// Go () 提交任务
func (p *pool) Go(f func()) {
	p.CtxGo(context.Background(), f)
}

// CtxGo () 真正提交任务（核心中的核心）
func (p *pool) CtxGo(ctx context.Context, f func()) {
	// 1. 从对象池拿一个 task（复用，不新建）
	t := taskPool.Get().(*task)
	t.ctx = ctx
	t.f = f

	// 2. 加锁，把任务加到队列尾部
	p.taskLock.Lock()
	if p.taskHead == nil {
		p.taskHead = t
		p.taskTail = t
	} else {
		p.taskTail.next = t
		p.taskTail = t
	}
	p.taskLock.Unlock()

	// 3. 任务数 +1
	atomic.AddInt32(&p.taskCount, 1)
	// 4. 判断：要不要扩容 worker？

	/*
		atomic.LoadInt32(&addr)   // 读：并发安全获取值
		atomic.StoreInt32(&addr, v) // 写：并发安全设置值
		atomic.AddInt32(&addr, 1)  // 加：并发安全 +1
	*/
	if (
	// 排队任务超过阈值 且 当前worker < 最大上限
	atomic.LoadInt32(&p.taskCount) >= p.config.ScaleThreshold &&
		p.WorkerCount() < atomic.LoadInt32(&p.cap)) || p.WorkerCount() == 0 { // 或者一个 worker 都没有
		// 增加 worker 计数
		p.incWorkerCount()

		// 从 workerPool 拿一个 worker
		w := workerPool.Get().(*worker)
		w.pool = p
		w.run() // 启动 worker
	}
}

// 设置 panic 处理
func (p *pool) SetPanicHandler(f func(context.Context, interface{})) {
	//panicHandler func(context.Context, interface{}) // 崩溃处理函数
	p.panicHandler = f
}

// 获取当前 worker 数量
func (p *pool) WorkerCount() int32 {
	return atomic.LoadInt32(&p.workerCount)
}

// worker 数 +1
func (p *pool) incWorkerCount() {
	atomic.AddInt32(&p.workerCount, 1)
}

// worker 数 -1
func (p *pool) decWorkerCount() {
	atomic.AddInt32(&p.workerCount, -1)
}
