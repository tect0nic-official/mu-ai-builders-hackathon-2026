use std::env;

#[derive(Debug, Clone)]
#[allow(dead_code)] // fields wired up when the engine gains real work
pub struct Config {
    pub port: u16,
    pub kafka_brokers: Vec<String>,
    pub database_url: String,
    pub redis_url: String,
}

fn required(key: &str) -> Result<String, String> {
    env::var(key)
        .ok()
        .filter(|v| !v.is_empty())
        .ok_or_else(|| format!("{key} is required"))
}

impl Config {
    pub fn from_env() -> Result<Self, String> {
        let port = match env::var("PORT") {
            Ok(v) => v.parse().map_err(|_| "PORT must be a number".to_string())?,
            Err(_) => 9000,
        };
        let kafka_brokers: Vec<String> = required("KAFKA_BROKERS")?
            .split(',')
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .collect();
        if kafka_brokers.is_empty() {
            return Err("KAFKA_BROKERS is required".into());
        }
        Ok(Self {
            port,
            kafka_brokers,
            database_url: required("DATABASE_URL")?,
            redis_url: required("REDIS_URL")?,
        })
    }
}
