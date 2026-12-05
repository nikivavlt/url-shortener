package broker

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nikivavlt/url-shortener/url/internal/domain"
	"github.com/nikivavlt/url-shortener/url/internal/metrics"
	"github.com/segmentio/kafka-go"
)

// Broker publishes click events to Kafka.
type Broker struct {
	broker *kafka.Writer
}

// New creates a Broker that writes through the given Kafka writer.
func New(broker *kafka.Writer) *Broker {
	return &Broker{broker: broker}
}

// WriteMessages encodes a click event as JSON and publishes it to Kafka.
func (b Broker) WriteMessages(ctx context.Context, message domain.BrokerMessage) error {
	data, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshal click event: %w", err)
	}

	if err := b.broker.WriteMessages(ctx, kafka.Message{Value: data}); err != nil {
		return fmt.Errorf("publish click event: %w", err)
	}

	metrics.KafkaMessagesProducedTotal.Inc()

	return nil
}
