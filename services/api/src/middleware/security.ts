import cors from "cors";
import helmet from "helmet";
import { rateLimit } from "express-rate-limit";
import type { RequestHandler } from "express";

export function security(origins: string[]): RequestHandler[] {
  return [
    helmet(),
    cors({
      origin: (origin, cb) => cb(null, !origin || origins.includes(origin)),
      credentials: true,
    }),
    // TODO: back with Redis store; stricter limits on auth endpoints.
    rateLimit({ windowMs: 60_000, limit: 300, standardHeaders: "draft-8", legacyHeaders: false }),
  ];
}
