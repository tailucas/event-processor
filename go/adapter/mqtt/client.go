package mqtt

import (
	"fmt"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type Client struct {
	inner mqtt.Client
}

func New(broker string, clientID string) (*Client, error) {
	opts := mqtt.NewClientOptions()
	opts.AddBroker(broker)
	opts.SetClientID(clientID)
	opts.SetCleanSession(true)
	opts.SetAutoReconnect(true)
	c := mqtt.NewClient(opts)
	if token := c.Connect(); token.Wait() && token.Error() != nil {
		return nil, token.Error()
	}
	return &Client{inner: c}, nil
}

func (c *Client) Subscribe(topic string, cb func(topic string, payload []byte, retained bool)) error {
	token := c.inner.Subscribe(topic, 0, func(_ mqtt.Client, m mqtt.Message) {
		cb(m.Topic(), m.Payload(), m.Retained())
	})
	token.Wait()
	return token.Error()
}

func (c *Client) Publish(topic string, payload []byte) error {
	token := c.inner.Publish(topic, 0, false, payload)
	token.Wait()
	return token.Error()
}

func (c *Client) Disconnect() {
	c.inner.Disconnect(250)
}

func BrokerURL(host string) string {
	return fmt.Sprintf("tcp://%s:1883", host)
}
