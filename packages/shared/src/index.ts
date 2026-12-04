import { z } from "zod";

export const IdempotencyKeySchema = z.string().min(8).max(128);
export type IdempotencyKey = z.infer<typeof IdempotencyKeySchema>;

export type ApiError = {
  code: string;
  message: string;
  details?: unknown;
};
