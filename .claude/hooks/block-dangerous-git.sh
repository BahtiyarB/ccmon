#!/bin/bash
#
# Blocks destructive git commands (push, reset --hard, clean, branch -D, etc.)
# before Claude Code executes them, per the git-guardrails-claude-code skill.
#
# NOTE: the upstream skill script parses tool_input.command with `jq`. jq is
# not installed on this machine (verified: `command -v jq` fails), and a
# missing jq makes the script silently exit 0 on every input instead of
# blocking — a fail-open bug for a safety hook. This copy extracts the
# command field with sed instead, so the guardrail works without adding a
# new external tool dependency to the environment.

INPUT=$(cat)
COMMAND=$(printf '%s' "$INPUT" | sed -E 's/.*"command"[[:space:]]*:[[:space:]]*"((\\.|[^"\\])*)".*/\1/')

DANGEROUS_PATTERNS=(
  "git push"
  "git reset --hard"
  "git clean -fd"
  "git clean -f"
  "git branch -D"
  "git checkout \."
  "git restore \."
  "push --force"
  "reset --hard"
)

for pattern in "${DANGEROUS_PATTERNS[@]}"; do
  if echo "$COMMAND" | grep -qE "$pattern"; then
    echo "BLOCKED: '$COMMAND' matches dangerous pattern '$pattern'. The user has prevented you from doing this." >&2
    exit 2
  fi
done

exit 0
