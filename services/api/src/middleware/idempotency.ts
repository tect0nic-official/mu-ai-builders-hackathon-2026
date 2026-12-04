import type { RequestHandler } from "express";
import { IdempotencyKeySchema } from "@mu/shared";

const MUTATING = new Set(["POST", "PUT", "PATCH", "DELETE"]);

// Stub: validates header only.
// TODO: store (key, user, request_hash) -> response in Redis (24h TTL); same key + different body -> 422.
export const idempotency: RequestHandler = (req, res, next) => {
  if (!MUTATING.has(req.method)) return next();
  const parsed = IdempotencyKeySchema.safeParse(req.header("Idempotency-Key"));
  if (!parsed.success) {
    res.status(400).json({ code: "idempotency_key_required", message: "Idempotency-Key header required" });
    return;
  }
  next();
};
