package render

import (
	"runtime"
	"sync"
)

// parallelWorkerCap 限制并行行合成的最大并发度（0 = 自动取 GOMAXPROCS，上限 8）。
// 仅在单测中显式设为 1 以验证串行/并行 bit-exact 等价，生产路径不改。
var parallelWorkerCap = 0

// parallelRows 把行区间 [y0, y1) 切分为若干连续行带并发执行 fn。
// 各 goroutine 写入目标位图的不同行带，像素互不重叠，因此无需加锁。
// 对过小的行区间退化为单线程，避免 goroutine 调度开销超过收益。
func parallelRows(y0, y1 int, fn func(a, b int)) {
	n := y1 - y0
	if n < 2 {
		if n == 1 {
			fn(y0, y1)
		}
		return
	}
	workers := parallelWorkerCap
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
		if workers > 8 {
			workers = 8 // 纯内存带宽型任务，超过 8 路易争抢带宽反变慢
		}
	}
	const minRows = 32
	if max := n / minRows; workers > max {
		workers = max
	}
	parallelRowsN(y0, y1, workers, fn)
}

// parallelRowsN 是并行行的实现，workers 为并发度（1 即串行）。
func parallelRowsN(y0, y1, workers int, fn func(a, b int)) {
	n := y1 - y0
	if n < 1 {
		return
	}
	if n == 1 || workers <= 1 {
		fn(y0, y1)
		return
	}
	chunk := (n + workers - 1) / workers
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		a := y0 + w*chunk
		if a >= y1 {
			wg.Done()
			continue
		}
		b := a + chunk
		if b > y1 {
			b = y1
		}
		go func(a, b int) {
			defer wg.Done()
			fn(a, b)
		}(a, b)
	}
	wg.Wait()
}
