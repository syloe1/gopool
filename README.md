# gopool

一个轻量级 Goroutine Pool 实现，整体思路参考了 [bytedance/gopkg/util/gopool](https://github.com/bytedance/gopkg/tree/main/util/gopool)。

这个版本的重点是：

- 对外通过 `Pool` 接口暴露能力
- 对内用 `pool`、`worker`、`task` 等结构体完成调度
- 通过 `sync.Pool` 复用 `task` 和 `worker`，减少频繁分配

## 项目目标

`gopool` 用来统一提交异步任务，而不是每次都直接 `go func() { ... }()`。

它做的事情主要有三件：

- 把任务放进队列
- 在需要时创建 `worker`
- 由 `worker` 串行地从队列中取任务执行

## 对外接口

### 1. 包级快捷入口

这些函数作用于包内置的默认池 `defaultPool`：

```go
func Go(f func())
func CtxGo(ctx context.Context, f func())
func SetCap(cap int32)
func SetPanicHandler(f func(context.Context, interface{}))
func WorkerCount() int32
```

适合不想自己管理池实例时直接使用。

### 2. `Pool` 接口

`Pool` 是整个项目最重要的抽象层：

```go
type Pool interface {
	Name() string
	SetCap(cap int32)

	Go(f func())
	CtxGo(ctx context.Context, f func())
	SetPanicHandler(f func(context.Context, interface{}))
	WorkerCount() int32
}
```

它定义了一个协程池应该具备的能力：

- `Name()`：返回池名称
- `SetCap()`：设置最大 `worker` 数量
- `Go()`：提交普通任务
- `CtxGo()`：提交带 `context.Context` 的任务
- `SetPanicHandler()`：设置任务 panic 时的处理函数
- `WorkerCount()`：查看当前活跃 `worker` 数量

### 3. 创建与注册

```go
func NewPool(name string, cap int32, config *Config) Pool
func GetPool(name string) Pool
func RegisterPool(p Pool) error
func NewConfig() *Config
```

- `NewPool(...)` 返回的是 `Pool` 接口
- 其真实实现类型是未导出的 `*pool`
- `RegisterPool(...)` 可以把一个池注册到全局 `poolMap`
- `GetPool(...)` 可以按名字取回已注册的池

这意味着调用方依赖的是接口，而不是具体结构体。

## 接口和结构体之间的关系

### 核心关系

```mermaid
graph TD
    A["包级函数 Go / CtxGo / SetCap / WorkerCount"] --> B["defaultPool : Pool"]
    C["业务代码直接持有 Pool"] --> D["NewPool(...)"]
    D --> E["*pool"]
    B --> E
    E --> F["Config"]
    E --> G["task 队列"]
    E --> H["worker"]
    H --> G
    G --> I["task"]
```

### 文字说明

- `Pool` 是抽象接口，负责定义“外面能怎么用”
- `pool` 是具体实现，负责保存状态、任务队列和 `worker` 数量
- `worker` 是执行者，真正运行 `go func()` 去消费任务
- `task` 是任务节点，内部保存 `ctx`、`f` 和链表指针 `next`
- `Config` 是池的扩容配置，目前主要控制 `ScaleThreshold`

可以把它们理解成下面这层关系：

- `Pool`：门面 / 契约
- `pool`：调度中心
- `worker`：执行单元
- `task`：队列中的任务载体
- `Config`：调度参数

## 主要结构体说明

### `Config`

定义位置：[`config.go`](./config.go)

```go
type Config struct {
	ScaleThreshold int32
}
```

作用：

- 控制什么时候扩容 `worker`
- `NewConfig()` 会给出默认值 `defaultScalaThreshold = 1`

当前实现里的含义是：

- 当排队任务数 `>= ScaleThreshold` 时，池会尝试新增 `worker`
- 当然，前提是当前 `worker` 数还没有超过 `cap`

### `pool`

定义位置：[`pool.go`](./pool.go)

`pool` 是未导出的核心结构体，也是 `Pool` 接口的实际实现者。

关键字段可以分成几组：

```go
type pool struct {
	name string
	cap  int32

	config *Config

	taskHead  *task
	taskTail  *task
	taskLock  sync.Mutex
	taskCount int32

	workerCount int32

	panicHandler func(context.Context, interface{})
}
```

字段职责：

- `name`：池名称
- `cap`：允许的最大 `worker` 数
- `config`：扩容策略
- `taskHead/taskTail`：任务链表头尾
- `taskLock`：保护任务队列
- `taskCount`：当前排队任务数
- `workerCount`：当前活跃 `worker` 数
- `panicHandler`：任务 panic 时的回调

### `worker`

定义位置：[`worker.go`](./worker.go)

```go
type worker struct {
	pool *pool
}
```

`worker` 很轻，只保存自己属于哪个 `pool`。

它的职责是：

- 从 `pool` 的任务链表中取任务
- 执行 `task.f()`
- 捕获 panic
- 没任务时退出并归还自身到 `workerPool`

### `task`

定义位置：[`pool.go`](./pool.go)

```go
type task struct {
	ctx  context.Context
	f    func()
	next *task
}
```

职责：

- `ctx`：给 panic handler 或日志使用
- `f`：真正要执行的业务函数
- `next`：把 `task` 串成一个单向链表

任务执行完成后会调用 `Recycle()`，放回全局 `taskPool` 复用。

## 调用链路

下面是一次任务提交到执行的完整过程：

1. 调用 `Go()` 或 `CtxGo()`
2. 最终进入 `(*pool).CtxGo(...)`
3. 从 `taskPool` 取一个 `task`
4. 将任务挂到 `pool` 的链表队列尾部
5. 增加 `taskCount`
6. 如果达到扩容条件，则创建或唤醒一个 `worker`
7. `worker` 从队列头取出 `task`
8. 执行 `task.f()`
9. 执行结束后回收 `task`
10. 如果队列空了，`worker` 自己退出并回收

## 扩容逻辑

当前 `CtxGo()` 中的扩容条件大致可以概括为：

```go
if (taskCount >= ScaleThreshold && workerCount < cap) || workerCount == 0 {
    // 创建 worker
}
```

这表示：

- 当任务积压达到阈值时，尝试新增 `worker`
- 即使没有达到阈值，只要当前一个 `worker` 都没有，也会先启动一个

所以这个实现偏向“按需创建”，而不是启动时一次性预热固定数量的 `worker`。

## panic 处理

每个 `worker` 执行任务时都会用 `defer` + `recover()` 兜底：

- 如果设置了 `panicHandler`，则交给用户自定义处理
- 如果没设置，则走默认日志输出

这样单个任务崩溃不会把整个协程池带崩。

## 默认池与自定义池

### 默认池

包初始化时会创建：

```go
defaultPool = NewPool("gopool.Default", math.MaxInt32, NewConfig())
```

因此你可以直接这样用：

```go
gopool.Go(func() {
    // do something
})
```

### 自定义池

如果你想区分业务池、控制上限或注册命名池，可以这样用：

```go
cfg := gopool.NewConfig()
cfg.ScaleThreshold = 1

p := gopool.NewPool("biz-pool", 32, cfg)
p.SetPanicHandler(func(ctx context.Context, r interface{}) {
    // handle panic
})

p.Go(func() {
    // business task
})
```

## 文件结构

- [`gopool.go`](./gopool.go)：包级默认池、池注册与快捷入口
- [`config.go`](./config.go)：配置定义
- [`pool.go`](./pool.go)：`Pool` 接口、`pool` 实现、`task` 定义
- [`worker.go`](./worker.go)：`worker` 执行逻辑
- [`pool_test.go`](./pool_test.go)：基本测试与 benchmark

## 一个值得注意的小点

代码里还定义了一个：

```go
type taskList struct {
	sync.Mutex
	taskHead *task
	taskTail *task
}
```

但当前实现并没有实际使用这个结构体，真正参与调度的是 `pool` 自己持有的：

- `taskHead`
- `taskTail`
- `taskLock`

如果后续你想继续重构，这个 `taskList` 可以考虑：

- 删除，保持实现简洁
- 或者正式接管任务队列，减少 `pool` 自身字段数量

## 总结

这个项目的设计核心可以概括成一句话：

> 对外暴露 `Pool` 接口，对内隐藏 `pool` 实现，再由 `worker` 消费 `task` 队列完成调度。

也就是：

- 调用方面向接口编程
- 协程池内部负责扩容和任务分发
- `worker` 和 `task` 通过对象池复用，降低运行期开销
