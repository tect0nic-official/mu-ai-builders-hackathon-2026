# Build context: repo root
FROM node:22-alpine AS base
ENV PNPM_HOME=/pnpm PATH=/pnpm:$PATH
RUN corepack enable
WORKDIR /repo

FROM base AS deps
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/
COPY packages/shared/package.json packages/shared/
COPY services/api/package.json services/api/
RUN --mount=type=cache,target=/pnpm/store pnpm install --frozen-lockfile --prod --filter @mu/api...

FROM base AS runner
ENV NODE_ENV=production PORT=4000
COPY --from=deps /repo/node_modules ./node_modules
COPY --from=deps /repo/packages/shared/node_modules packages/shared/node_modules
COPY --from=deps /repo/services/api/node_modules services/api/node_modules
COPY package.json tsconfig.base.json ./
COPY packages/shared packages/shared
COPY services/api services/api
RUN addgroup -S app && adduser -S app -G app
USER app
WORKDIR /repo/services/api
EXPOSE 4000
CMD ["node_modules/.bin/tsx", "src/index.ts"]
