package queue

import "github.com/BREACH1247/ProboAgent/internal/signal"

type Queue interface {
	Publish(sig signal.Signal) error
	Subscribe() <-chan signal.Signal
	Close()
}
