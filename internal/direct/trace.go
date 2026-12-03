package direct

import (
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	traceCounterMin = 1000
	traceCounterMax = 9000
)

var (
	traceCounter atomic.Uint32
	traceIPOnce  sync.Once
	traceIPHex   string
)

// newTraceID builds a SOFATracer-shaped trace id, as the Java client does:
// 8 hex digits of the local IPv4, 13-digit epoch milliseconds, a 4-digit
// counter cycling through 1000-9000, then the process id. The server accepts
// any string; the shape keeps the id usable with SOFATracer log tooling.
func newTraceID() string {
	return fmt.Sprintf("%s%013d%04d%d", localIPHex(), time.Now().UnixMilli(), nextTraceCounter(), os.Getpid())
}

func nextTraceCounter() uint32 {
	for {
		cur := traceCounter.Load()
		next := cur + 1
		if cur < traceCounterMin || next > traceCounterMax {
			next = traceCounterMin
		}
		if traceCounter.CompareAndSwap(cur, next) {
			return next
		}
	}
}

func localIPHex() string {
	traceIPOnce.Do(func() {
		traceIPHex = "7f000001"
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP.IsLoopback() {
				continue
			}
			if v4 := ipNet.IP.To4(); v4 != nil {
				traceIPHex = fmt.Sprintf("%02x%02x%02x%02x", v4[0], v4[1], v4[2], v4[3])
				return
			}
		}
	})
	return traceIPHex
}
