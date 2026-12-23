package parallel

import (
	"runtime"
	"sync"
	"sync/atomic"
)

func For(n, grain int, worker func(w int) func(i int)) {
	workers := min(runtime.GOMAXPROCS(0), (n+grain-1)/grain)
	if workers <= 1 {
		if n > 0 {
			do := worker(0)
			for i := range n {
				do(i)
			}
		}
		return
	}
	var next atomic.Int64
	var group sync.WaitGroup
	for w := range workers {
		group.Go(func() {
			do := worker(w)
			for i := next.Add(1) - 1; i < int64(n); i = next.Add(1) - 1 {
				do(int(i))
			}
		})
	}
	group.Wait()
}
