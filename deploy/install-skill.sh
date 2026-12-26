#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
SKILL_SRC="${ROOT_DIR}/skills/t3-software-factory"
TARGET_DIR="${1:-${HOME}/.agents/skills/t3-software-factory}"

mkdir -p "$(dirname "${TARGET_DIR}")"
rm -rf "${TARGET_DIR}"
cp -R "${SKILL_SRC}" "${TARGET_DIR}"
echo "Installed t3-software-factory skill to ${TARGET_DIR}"
