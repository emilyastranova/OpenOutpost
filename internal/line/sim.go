package line

import (
	"math/rand/v2"
	"net"
	"sync"
)

// Cable is a make-believe line between two ports on this computer. Now and
// then it damages a byte.
type Cable struct {
	Noise float64 // share of bytes that arrive wrong
	mu    sync.Mutex
	ends  [2]net.Conn
	Bytes int
}

// Serve passes on what arrives at one end, 0 or 1, until it is closed.
func (c *Cable) Serve(end int, conn net.Conn) {
	defer conn.Close()
	c.mu.Lock()
	c.ends[end] = conn
	c.mu.Unlock()
	b := make([]byte, 512)
	for {
		n, err := conn.Read(b)
		for i := range b[:n] {
			if rand.Float64() < c.Noise {
				b[i] ^= byte(1 + rand.IntN(255))
			}
		}
		c.mu.Lock()
		other := c.ends[1-end]
		c.Bytes += n
		c.mu.Unlock()
		if other != nil {
			other.Write(b[:n])
		}
		if err != nil {
			return
		}
	}
}

func (c *Cable) Count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Bytes
}
