let counter = 0;

/** Generates one key per user tap; callers must reuse it when retrying the same request. */
export function newIdempotencyKey(): string {
  counter = (counter + 1) % 0xffffff;
  const random = Math.random().toString(36).slice(2, 10);
  return `${Date.now().toString(36)}-${random}-${counter.toString(36)}`;
}
