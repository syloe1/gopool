package gopool

import (
	"context"
	"fmt"
	"math"
	"sync"
)

var defaultPool Pool

var poolMap sync.Map

func init() {
	defaultPool = NewPool("gopool.Default", math.MaxInt32, NewConfig())
}

func Go(f func()) {
	CtxGo(context.Background(), f)
}
func CtxGo(ctx context.Context, f func()) {
	defaultPool.CtxGo(ctx, f)
}
func SetCap(cap int32) {
	defaultPool.SetCap(cap)
}
func SetPanicHandler(f func(context.Context, interface{})) {
	defaultPool.SetPanicHandler(f)
}
func WorkerCount() int32 {
	return defaultPool.WorkerCount()
}

func GetPool(name string) Pool {
	p, ok := poolMap.Load(name)
	if !ok {
		return nil
	}
	//把一个模糊的 interface{} 类型，强行还原成真正的 Pool 类型
	return p.(Pool)
}

func RegisterPool(p Pool) error {
	// 1. 把协程池 p 存到 poolMap 里，key 是 p.Name()
	// 如果名字已经存在：loaded = true
	// 如果名字不存在：loaded = false，并且把 p 存进去
	_, loaded := poolMap.LoadOrStore(p.Name(), p)
	// 2. 如果名字重复了 → 返回错误
	if loaded {
		return fmt.Errorf("name: %s already registered", p.Name())
	}
	return nil
}
