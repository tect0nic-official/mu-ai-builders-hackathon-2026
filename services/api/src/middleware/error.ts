import type { ErrorRequestHandler } from "express";
import type { ApiError } from "@mu/shared";

export const errorHandler: ErrorRequestHandler = (err, _req, res, _next) => {
  console.error(err);
  const body: ApiError = { code: "internal_error", message: "Internal server error" };
  res.status(500).json(body);
};
