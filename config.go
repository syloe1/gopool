package gopool

//定义一个 “扩容阈值”，控制协程池什么时候新建协程。
const (
	// 默认扩容阈值：队列>1就扩容
	//任务队列里有 ≥1 个任务在排队，就新建协程
	defaultScalaThreshold = 1
)

//你可以通过修改这个值，控制协程池 “多忙才扩容”。
type Config struct {
	ScaleThreshold int32
}

func NewConfig() *Config {
	c := &Config{
		ScaleThreshold: defaultScalaThreshold,
	}
	return c
}
