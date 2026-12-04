import { createApp } from "./app.js";
import { loadEnv } from "./config/env.js";

const env = loadEnv();
const server = createApp(env.CORS_ORIGINS).listen(env.PORT, () => {
  console.log(`api listening on :${env.PORT}`);
});

for (const sig of ["SIGINT", "SIGTERM"] as const) {
  process.on(sig, () => server.close(() => process.exit(0)));
}
