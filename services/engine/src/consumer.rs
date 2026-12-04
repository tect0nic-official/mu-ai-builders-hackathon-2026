use crate::config::Config;

/// Kafka consumer stub (rskafka). Consumers must be idempotent: dedupe by event id.
pub async fn run(cfg: Config) {
    // TODO: connect with rskafka::client::ClientBuilder::new(cfg.kafka_brokers) and consume.
    tracing::info!(brokers = ?cfg.kafka_brokers, "consumer not implemented");
}
