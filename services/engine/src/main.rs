mod config;
mod consumer;

use axum::{Json, Router, routing::get};
use serde::Serialize;
use tokio::{net::TcpListener, signal};

#[derive(Serialize)]
struct Status {
    status: &'static str,
}

async fn healthz() -> Json<Status> {
    Json(Status { status: "ok" })
}

// TODO: check kafka connectivity.
async fn readyz() -> Json<Status> {
    Json(Status { status: "ready" })
}

async fn shutdown_signal() {
    let ctrl_c = async {
        let _ = signal::ctrl_c().await;
    };
    #[cfg(unix)]
    let term = async {
        if let Ok(mut s) = signal::unix::signal(signal::unix::SignalKind::terminate()) {
            s.recv().await;
        }
    };
    #[cfg(not(unix))]
    let term = std::future::pending::<()>();
    tokio::select! { _ = ctrl_c => {}, _ = term => {} }
}

#[tokio::main]
async fn main() {
    tracing_subscriber::fmt().json().init();

    let cfg = match config::Config::from_env() {
        Ok(c) => c,
        Err(e) => {
            tracing::error!(error = %e, "invalid config");
            std::process::exit(1);
        }
    };

    let app = Router::new()
        .route("/healthz", get(healthz))
        .route("/readyz", get(readyz));
    let listener = TcpListener::bind(("0.0.0.0", cfg.port))
        .await
        .expect("bind listener");
    tracing::info!(port = cfg.port, "engine listening");

    tokio::spawn(consumer::run(cfg));
    axum::serve(listener, app)
        .with_graceful_shutdown(shutdown_signal())
        .await
        .expect("server error");
}
