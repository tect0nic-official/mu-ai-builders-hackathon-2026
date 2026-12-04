import express from "express";
import { security } from "./middleware/security.js";
import { errorHandler } from "./middleware/error.js";
import { health } from "./routes/health.js";

export function createApp(corsOrigins: string[]) {
  const app = express();
  app.disable("x-powered-by");
  app.use(...security(corsOrigins));
  app.use(express.json({ limit: "100kb" }));
  app.use(health);
  app.use(errorHandler);
  return app;
}
