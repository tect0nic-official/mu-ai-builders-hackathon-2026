package kafka

import "github.com/twmb/franz-go/pkg/kgo"

func New(brokers []string) (*kgo.Client, error) {
	return kgo.NewClient(kgo.SeedBrokers(brokers...))
}
