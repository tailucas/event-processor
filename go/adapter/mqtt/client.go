package mqtt

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

var ErrNotConnected = errors.New("mqtt not connected")

type Client struct {
	inner     mqtt.Client
	mu        sync.Mutex
	topic     string
	cb        func(topic string, payload []byte, retained bool)
	onConnect []func()
}

func New(broker string, clientID string) (*Client, error) {
	opts := mqtt.NewClientOptions()
	opts.AddBroker(broker)
	opts.SetClientID(clientID)
	opts.SetCleanSession(true)
	opts.SetAutoReconnect(true)
	opts.SetConnectRetry(true)
	opts.SetConnectRetryInterval(5 * time.Second)
	opts.SetConnectTimeout(5 * time.Second)
	// The callback performs blocking event processing; each handler must run
	// in its own goroutine so it cannot stall Paho's message router.
	opts.SetOrderMatters(false)

	client := &Client{}
	opts.SetOnConnectHandler(func(_ mqtt.Client) {
		slog.Info("MQTT connected", "broker", broker)
		client.mu.Lock()
		topic, cb := client.topic, client.cb
		hooks := append([]func(){}, client.onConnect...)
		client.mu.Unlock()
		if topic != "" && cb != nil {
			if err := client.subscribeNow(topic, cb); err != nil {
				slog.Error("MQTT resubscribe failed", "topic", topic, "err", err)
			}
		}
		for _, hook := range hooks {
			hook()
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		slog.Error("MQTT connection lost", "err", err)
	})

	client.inner = mqtt.NewClient(opts)
	// ConnectRetry makes the connect goroutine retry in the background, so do
	// not block startup (or Ring discovery) waiting for a transient broker loss.
	client.inner.Connect()
	return client, nil
}

func (c *Client) IsConnected() bool {
	// Paho's IsConnected also returns true while a ConnectRetry attempt is
	// still in progress; IsConnectionOpen only reports an established link.
	return c.inner != nil && c.inner.IsConnectionOpen()
}

// OnConnect registers a callback that runs after every successful connect or
// reconnect (or immediately if already connected).
func (c *Client) OnConnect(fn func()) {
	if fn == nil {
		return
	}
	c.mu.Lock()
	c.onConnect = append(c.onConnect, fn)
	connected := c.inner != nil && c.inner.IsConnected()
	c.mu.Unlock()
	if connected {
		fn()
	}
}

func (c *Client) Subscribe(topic string, cb func(topic string, payload []byte, retained bool)) error {
	c.mu.Lock()
	c.topic = topic
	c.cb = cb
	c.mu.Unlock()
	if c.IsConnected() {
		return c.subscribeNow(topic, cb)
	}
	return nil
}

func (c *Client) subscribeNow(topic string, cb func(topic string, payload []byte, retained bool)) error {
	token := c.inner.Subscribe(topic, 0, func(_ mqtt.Client, m mqtt.Message) {
		cb(m.Topic(), m.Payload(), m.Retained())
	})
	if !token.WaitTimeout(10 * time.Second) {
		return errors.New("mqtt subscribe timed out")
	}
	return token.Error()
}

func (c *Client) Publish(topic string, payload []byte) error {
	if !c.IsConnected() {
		return ErrNotConnected
	}
	token := c.inner.Publish(topic, 0, false, payload)
	if !token.WaitTimeout(5 * time.Second) {
		return errors.New("mqtt publish timed out")
	}
	return token.Error()
}

func (c *Client) Disconnect() {
	if c.inner != nil {
		c.inner.Disconnect(250)
	}
}

func BrokerURL(host string) string {
	return fmt.Sprintf("tcp://%s:1883", host)
}
