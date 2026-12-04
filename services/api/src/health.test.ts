import request from "supertest";
import { describe, expect, it } from "vitest";
import { createApp } from "./app.js";

describe("health", () => {
  const app = createApp(["http://localhost:3000"]);
  it("GET /healthz", async () => {
    const res = await request(app).get("/healthz");
    expect(res.status).toBe(200);
    expect(res.body).toEqual({ status: "ok" });
  });
  it("GET /readyz", async () => {
    expect((await request(app).get("/readyz")).status).toBe(200);
  });
});
