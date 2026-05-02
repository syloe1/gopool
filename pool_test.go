package gopool

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

const benchmarkTime = 10000

func DoCopyStack(a, b int) int {
	if b < 100 {
		return DoCopyStack(0, b+1)
	}
	return 0
}

func testFunc() {
	DoCopyStack(0, 0)
}
func testPanicFunc() {
	panic("test")
}

// 协程池是否正常工作（不丢任务）
func TestPool(t *testing.T) {
	p := NewPool("test", 100, NewConfig())
	var n int32           // 计数器
	var wg sync.WaitGroup // 等待所有任务完成
	for i := 0; i < 2000; i++ {
		wg.Add(1)
		p.Go(func() { // 用协程池执行
			defer wg.Done()
			atomic.AddInt32(&n, 1)
		})
	}
	wg.Wait()
	if n != 2000 {
		t.Error(n)
	}
}
func TestPoolPanic(t *testing.T) {
	p := NewPool("test", 100, NewConfig())
	p.Go(testPanicFunc) // 提交一个会 panic 的任务
}

func BenchmarkPool(b *testing.B) {
	config := NewConfig()
	config.ScaleThreshold = 1                                       // 协程池立即扩容
	p := NewPool("benchmark", int32(runtime.GOMAXPROCS(0)), config) // 池大小 = CPU核心数
	var wg sync.WaitGroup
	b.ReportAllocs() // 报告内存分配
	b.ResetTimer()   // 重置计时器，开始正式测试
	// 跑 b.N 轮（测试框架自动控制）
	for i := 0; i < b.N; i++ {
		wg.Add(benchmarkTime)
		// 每轮提交 10000 个任务
		for j := 0; j < benchmarkTime; j++ {
			p.Go(func() {
				testFunc()
				wg.Done()
			})
		}
		wg.Wait()
	}
}

func BenchmarkGo(b *testing.B) {
	var wg sync.WaitGroup
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wg.Add(benchmarkTime)
		for j := 0; j < benchmarkTime; j++ {
			// 直接用原生 go 关键字
			go func() {
				testFunc()
				wg.Done()
			}()
		}
		wg.Wait()
	}
}
