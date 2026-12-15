#!/usr/bin/env bash
# Formata o arquivo .go que o Claude Code acabou de criar ou editar.
# Recebe no stdin o JSON do hook PostToolUse; o caminho está em tool_input.file_path.
set -euo pipefail

file=$(jq -r '.tool_input.file_path // empty')

[[ "$file" == *.go ]] || exit 0
[[ -f "$file" ]] || exit 0
command -v gofmt >/dev/null 2>&1 || exit 0

gofmt -w "$file"
