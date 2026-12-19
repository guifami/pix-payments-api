package kafka

import (
	"time"

	"github.com/segmentio/kafka-go"
)

// NewReader joins a consumer group, so each event goes to a single instance.
func NewReader(broker, topic, groupID string) *kafka.Reader {
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers: []string{broker},
		Topic:   topic,
		GroupID: groupID,
		// Closing the reader waits for the query in progress. The default of 10 seconds is as long
		// as Docker waits before it kills the application.
		MaxWait: time.Second,
	})
}
