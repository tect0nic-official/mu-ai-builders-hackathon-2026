import { Router } from "express";

export const health = Router();

health.get("/healthz", (_req, res) => {
  res.json({ status: "ok" });
});

// TODO: check mongo/postgres/redis connectivity.
health.get("/readyz", (_req, res) => {
  res.json({ status: "ready" });
});
