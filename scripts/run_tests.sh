#!/usr/bin/env bash
# Lance la série des tests de scripts/tests/.
# Usage :
#   scripts/run_tests.sh            # tous les scripts test_*.py
#   scripts/run_tests.sh test_F     # scripts dont le nom contient test_F
#   scripts/run_tests.sh -v         # affiche aussi la sortie stderr des tests
set -u

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TESTS_DIR="$HERE/tests"
REPO_ROOT="$(cd "$HERE/.." && pwd)"

# Source le venv local s'il existe (python + dépendances comme cryptography).
for venv in "$REPO_ROOT/.venv" "$HOME/venv"; do
    if [ -f "$venv/bin/activate" ]; then
        # shellcheck disable=SC1090
        . "$venv/bin/activate"
        break
    fi
done

PYTHON="${PYTHON:-python3}"
if ! command -v "$PYTHON" >/dev/null 2>&1; then
    echo "python3 introuvable" >&2
    exit 2
fi

VERBOSE=0
FILTER=""
for arg in "$@"; do
    case "$arg" in
        -v|--verbose) VERBOSE=1 ;;
        *) FILTER="$arg" ;;
    esac
done

shopt -s nullglob
scripts=()
for path in "$TESTS_DIR"/test_*.py; do
    name="$(basename "$path")"
    if [ -n "$FILTER" ] && [[ "$name" != *"$FILTER"* ]]; then
        continue
    fi
    scripts+=("$path")
done

if [ "${#scripts[@]}" -eq 0 ]; then
    echo "Aucun script trouvé dans $TESTS_DIR (filtre: ${FILTER:-aucun})" >&2
    exit 2
fi

echo "=== uchat tests (${#scripts[@]} scripts) ==="
passed=0
failed=0
failed_names=()

for path in "${scripts[@]}"; do
    name="$(basename "$path")"
    if [ "$VERBOSE" -eq 1 ]; then
        out=$(timeout 180 "$PYTHON" "$path" 2>&1)
        rc=$?
    else
        out=$(timeout 180 "$PYTHON" "$path" 2>/dev/null)
        rc=$?
    fi
    line="$(printf '%s\n' "$out" | tail -n 1)"
    if [ "$rc" -eq 0 ]; then
        passed=$((passed + 1))
    else
        failed=$((failed + 1))
        failed_names+=("$name")
    fi
    printf '%-45s %s\n' "$name" "${line:-[FAIL] (code $rc)}"
    if [ "$VERBOSE" -eq 1 ] && [ "$rc" -ne 0 ]; then
        printf '%s\n' "$out" | sed 's/^/    /' | tail -n 20
    fi
done

echo "=== résultat : $passed OK, $failed FAIL ==="
if [ "$failed" -gt 0 ]; then
    echo "Échecs : ${failed_names[*]}"
    exit 1
fi
exit 0
