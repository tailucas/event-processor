package rabbitmq

import (
	"errors"
	"testing"
)

func TestBrokerWithoutConnection(t *testing.T) {
	b := NewBroker()
	if _, err := b.Channel(); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("err=%v", err)
	}
	if b.Connection() != nil {
		t.Fatal("expected nil connection")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBrokerURL(t *testing.T) {
	if got := URL("broker.local"); got != "amqp://guest:guest@broker.local:5672/" {
		t.Fatalf("got=%s", got)
	}
}
