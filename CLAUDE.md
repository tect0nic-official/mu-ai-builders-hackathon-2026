@AGENTS.md

Claude-specific:
- Opus session = supervisor only. Delegate implementation to `sonnet-worker` / `haiku-worker` subagents or `opencode run -m <free-model>`.
- Never add `Co-Authored-By` or "Generated with Claude Code" lines.
- Verify with lint/typecheck/tests only. Never build images or production bundles locally.
