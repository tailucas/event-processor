package rabbitmq

import (
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

type Connection struct {
	conn    *amqp.Connection
	channel *amqp.Channel
}

func Dial(url string) (*Connection, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &Connection{conn: conn, channel: ch}, nil
}

func (c *Connection) Conn() *amqp.Connection { return c.conn }
func (c *Connection) Channel() *amqp.Channel { return c.channel }
func (c *Connection) Close() error {
	if c.channel != nil {
		c.channel.Close()
	}
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func URL(host string) string {
	return fmt.Sprintf("amqp://guest:guest@%s:5672/", host)
}
