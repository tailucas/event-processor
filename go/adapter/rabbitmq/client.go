package rabbitmq

import (
	"errors"
	"fmt"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"
)

var ErrNotConnected = errors.New("rabbitmq not connected")

// Broker owns the current shared RabbitMQ connection. Event publishing and
// the consumer manager may reconnect independently of the process lifetime.
type Broker struct {
	mu   sync.RWMutex
	conn *amqp.Connection
}

func NewBroker() *Broker { return &Broker{} }

func (b *Broker) SetConnection(conn *amqp.Connection) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.conn = conn
}

func (b *Broker) ClearConnection(conn *amqp.Connection) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == conn {
		b.conn = nil
	}
}

func (b *Broker) Connection() *amqp.Connection {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.conn
}

func (b *Broker) Channel() (*amqp.Channel, error) {
	conn := b.Connection()
	if conn == nil || conn.IsClosed() {
		return nil, ErrNotConnected
	}
	return conn.Channel()
}

func (b *Broker) Close() error {
	b.mu.Lock()
	conn := b.conn
	b.conn = nil
	b.mu.Unlock()
	if conn == nil || conn.IsClosed() {
		return nil
	}
	return conn.Close()
}

func URL(host string) string {
	return fmt.Sprintf("amqp://guest:guest@%s:5672/", host)
}
