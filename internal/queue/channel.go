package queue

import (
	"fmt"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

type ChannelQueue struct {
	ch     chan signal.Signal
	closed chan struct{}
}

func NewChannelQueue(buf int) *ChannelQueue {
	return &ChannelQueue{
		ch:     make(chan signal.Signal, buf),
		closed: make(chan struct{}),
	}
}

func (q *ChannelQueue) Publish(sig signal.Signal) error {
	select {
	case <-q.closed:
		return fmt.Errorf("queue closed")
	default:
	}
	select {
	case q.ch <- sig:
		return nil
	case <-q.closed:
		return fmt.Errorf("queue closed")
	}
}

func (q *ChannelQueue) Subscribe() <-chan signal.Signal {
	return q.ch
}

func (q *ChannelQueue) Close() {
	close(q.closed)
}
