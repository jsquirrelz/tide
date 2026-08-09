#!/usr/bin/env bash
# check-pricing-drift-openai.sh — fetch OpenAI pricing docs and diff against
# the compiled OpenAI price table in internal/pricing/pricing.go.
#
# D-15: the structural sibling of check-pricing-drift.sh (Anthropic), run
# weekly via .github/workflows/pricing-drift.yaml or locally:
#   ./hack/check-pricing-drift-openai.sh
#
# D-15 recorded operator override: OpenAI's rows are docs-sourced (no
# console-verified replay before billable dispatch) — this drift check is
# exactly the mechanism that makes that snapshot's staleness self-correcting.
#
# Exit codes:
#   0 — no drift detected; compiled table matches published pricing page
#   1 — drift detected; one line per drifted entry: "MODEL DIMENSION TABLE_CENTS LIVE_CENTS"
#   2 — fetch failed; do NOT file a drift issue for network failures
#
# Usage notes:
#   - POSIX tools only (grep, awk, sed); no jq or python dependency.
#   - Prices on the published page are in USD per million tokens; this script
#     converts to cents per million (multiply by 100) for comparison against
#     the compiled table's integer cents/MTok values.
#   - Models absent from the compiled table but present on the live page are
#     reported as "missing from table" drift.
#   - Models in the compiled table but absent from the live page are informational
#     only (page may rename sections) — no drift exit.
#   - Unparseable price entries (model heading found but price line not parseable)
#     are reported as parse errors and exit 1 so the operator can investigate.
#   - The OpenAI pricing page has already moved domains once during this
#     project's research (platform.openai.com/docs/pricing -> the URL below);
#     curl -fsSL follows redirects, so a future single-hop move is tolerated,
#     but a 404/unreachable host after a bigger restructure must still exit 2,
#     never be silently swallowed as "no drift."
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# The bare (non-.md) URL renders a client-side HTML app with no parseable
# pipe-table markup. Appending .md (the same convention the Anthropic sibling
# uses via platform.claude.com's own .md URL) returns the raw Markdown source
# — verified live 2026-08-08: the page's own banner even documents this
# ("Markdown versions of documentation pages are available by appending .md
# to the page URL").
# Overridable via the environment (unlike the Anthropic sibling's hardcoded
# literal) so a fetch-failure exit-code test can point this at an
# unreachable host without editing the script.
PRICING_URL="${PRICING_URL:-https://developers.openai.com/api/docs/pricing.md}"
PRICING_TMP="$(mktemp /tmp/openai-pricing-XXXXXX)"
# BSD/macOS mktemp only randomizes TRAILING X's — a suffix after the X's makes
# the path literal and predictable, and a second run after an interrupted one
# fails with "File exists" (misread as drift under set -e). Clean up on any
# exit, including interrupts, so a leftover file never breaks the next run.
trap 'rm -f "${PRICING_TMP}"' EXIT

# ---------------------------------------------------------------------------
# Step 1: Fetch the live pricing page
# ---------------------------------------------------------------------------
if ! curl -fsSL \
        --retry 5 --retry-delay 3 --retry-all-errors --retry-connrefused \
        --connect-timeout 30 \
        -o "${PRICING_TMP}" \
        "${PRICING_URL}"; then
    echo "ERROR: failed to fetch pricing page from ${PRICING_URL}" >&2
    rm -f "${PRICING_TMP}"
    exit 2
fi

if [ ! -s "${PRICING_TMP}" ]; then
    echo "ERROR: pricing page fetch returned empty body from ${PRICING_URL}" >&2
    rm -f "${PRICING_TMP}"
    exit 2
fi

# ---------------------------------------------------------------------------
# Step 2: Extract compiled model IDs and prices from pricing.go
# ---------------------------------------------------------------------------
PRICING_GO="${REPO_ROOT}/internal/pricing/pricing.go"
if [ ! -f "${PRICING_GO}" ]; then
    echo "ERROR: ${PRICING_GO} not found — run from repo root or adjust REPO_ROOT" >&2
    rm -f "${PRICING_TMP}"
    exit 2
fi

# Extract model IDs from the compiled table: lines matching "gpt-..." key entries.
COMPILED_MODELS=$(grep -oE '"gpt-[a-z0-9.-]+"' "${PRICING_GO}" | tr -d '"' | sort -u)

if [ -z "${COMPILED_MODELS}" ]; then
    echo "ERROR: no model IDs found in ${PRICING_GO} — file format may have changed" >&2
    rm -f "${PRICING_TMP}"
    exit 2
fi

# ---------------------------------------------------------------------------
# Step 3: Parse live page prices and compare against compiled table
# ---------------------------------------------------------------------------
DRIFT_LINES=""
PARSE_ERRORS=""

# For each compiled model ID, attempt to find its pricing row on the live page.
# Mirrors check-pricing-drift.sh's header-anchored extraction: remember the
# input/output/cached-input column indexes from the most recent table header
# row, then print those cells from the first priced row whose model cell
# matches. The model cell may carry a display name or a raw ID — the match
# pattern tolerates hyphen/space/dot separators in either form.
while IFS= read -r MODEL; do
    MODEL_PAT=$(printf '%s' "${MODEL}" | sed 's/[.-]/[ .-]/g')

    # Output: one TAB-separated line: input, output, cached-input.
    #
    # Boundary check (match()+RSTART/RLENGTH, not a bare `~`): OpenAI's model
    # family uses real string-prefix relationships ("gpt-5.4" is a literal
    # prefix of "gpt-5.4-mini"/"gpt-5.4-nano"/"gpt-5.4-pro", unlike the
    # Anthropic table's non-prefixing IDs) — an unanchored substring match
    # risks resolving "gpt-5.4" against a longer sibling's row depending on
    # page ordering. Requiring the character immediately after the match to
    # be neither alphanumeric, a dot, nor a hyphen (or end-of-cell) rejects
    # those false-prefix hits while still tolerating trailing annotations
    # like " (<272K context length)".
    ROW_CELLS=$(awk -v model="${MODEL_PAT}" '
        BEGIN { FS = "|"; in_col = 0; out_col = 0; ci_col = 0 }
        /^\|/ {
            low = tolower($0)
            if (low !~ /\$/) {
                # No prices on the line — candidate header row. Require both an
                # input and an output column label before trusting the indexes.
                if (low ~ /input/ && low ~ /output/) {
                    in_col = 0; out_col = 0; ci_col = 0
                    for (i = 2; i <= NF; i++) {
                        cell = tolower($i)
                        if (cell ~ /cach/ && cell ~ /input/ && ci_col == 0) ci_col = i
                        else if (cell ~ /input/ && in_col == 0) in_col = i
                        else if (cell ~ /output/ && out_col == 0) out_col = i
                    }
                }
                next
            }
            if (in_col == 0 || out_col == 0) next
            modelCell = tolower($2)
            gsub(/^[ \t]+|[ \t]+$/, "", modelCell)
            if (match(modelCell, model)) {
                after = substr(modelCell, RSTART + RLENGTH, 1)
                if (after == "" || after !~ /[a-z0-9.-]/) {
                    printf "%s\t%s\t%s\n", $(in_col), $(out_col), \
                        (ci_col > 0 ? $(ci_col) : "")
                    exit
                }
            }
        }
    ' "${PRICING_TMP}")

    if [ -z "${ROW_CELLS}" ]; then
        if grep -qiE "${MODEL_PAT}" "${PRICING_TMP}"; then
            # Mentioned on the page but no header-anchored pricing row parsed —
            # the table layout may have changed; surface as a parse error.
            PARSE_ERRORS="${PARSE_ERRORS}UNPARSEABLE: ${MODEL} — model mentioned on page but no header-anchored pricing row found; page format may have changed\n"
        fi
        # Otherwise: model absent from the live page — informational only.
        continue
    fi

    # Extract one dollar amount per column cell ("$5.00", "$0.075", "$30").
    INPUT_DOLLARS=$(printf '%s' "${ROW_CELLS}" | cut -f1 | grep -oE '\$[0-9]+(\.[0-9]+)?' | head -1 | tr -d '$' || true)
    OUTPUT_DOLLARS=$(printf '%s' "${ROW_CELLS}" | cut -f2 | grep -oE '\$[0-9]+(\.[0-9]+)?' | head -1 | tr -d '$' || true)
    CACHED_INPUT_DOLLARS=$(printf '%s' "${ROW_CELLS}" | cut -f3 | grep -oE '\$[0-9]+(\.[0-9]+)?' | head -1 | tr -d '$' || true)

    if [ -z "${INPUT_DOLLARS}" ] || [ -z "${OUTPUT_DOLLARS}" ]; then
        # Row found but prices not parseable — report as parse error.
        PARSE_ERRORS="${PARSE_ERRORS}UNPARSEABLE: ${MODEL} — pricing row found but price values not parseable; page format may have changed\n  Row: ${ROW_CELLS}\n"
        continue
    fi

    # Convert dollar amounts to cents (multiply by 100). %.0f rounds to the
    # nearest cent; %d would truncate binary-inexact products.
    INPUT_LIVE_CENTS=$(awk "BEGIN { printf \"%.0f\", ${INPUT_DOLLARS} * 100 }")
    OUTPUT_LIVE_CENTS=$(awk "BEGIN { printf \"%.0f\", ${OUTPUT_DOLLARS} * 100 }")

    # Extract compiled values for this model from pricing.go. Table entries
    # look like:
    #   "gpt-5.4-nano": {
    #       InputCentsPerMTok:  20,
    #       OutputCentsPerMTok: 125,
    MODEL_BLOCK=$(awk "
        /\"${MODEL}\"[[:space:]]*:/ { found=1; next }
        found && /}/ { exit }
        found { print }
    " "${PRICING_GO}")

    INPUT_COMPILED=$(printf '%s' "${MODEL_BLOCK}" | grep 'InputCentsPerMTok' | grep -oE '[0-9]+' | head -1 || echo "")
    OUTPUT_COMPILED=$(printf '%s' "${MODEL_BLOCK}" | grep 'OutputCentsPerMTok' | grep -oE '[0-9]+' | head -1 || echo "")
    CACHED_INPUT_COMPILED=$(printf '%s' "${MODEL_BLOCK}" | grep 'CacheReadCentsPerMTok' | grep -oE '[0-9]+' | head -1 || echo "")

    if [ -z "${INPUT_COMPILED}" ] || [ -z "${OUTPUT_COMPILED}" ]; then
        PARSE_ERRORS="${PARSE_ERRORS}UNPARSEABLE: ${MODEL} compiled values — pricing.go parse error; file format may have changed\n"
        continue
    fi

    # Compare input price.
    if [ "${INPUT_COMPILED}" != "${INPUT_LIVE_CENTS}" ]; then
        DRIFT_LINES="${DRIFT_LINES}DRIFT: ${MODEL} input ${INPUT_COMPILED} cents/MTok compiled vs ${INPUT_LIVE_CENTS} cents/MTok live\n"
    fi

    # Compare output price.
    if [ "${OUTPUT_COMPILED}" != "${OUTPUT_LIVE_CENTS}" ]; then
        DRIFT_LINES="${DRIFT_LINES}DRIFT: ${MODEL} output ${OUTPUT_COMPILED} cents/MTok compiled vs ${OUTPUT_LIVE_CENTS} cents/MTok live\n"
    fi

    # Compare cached-input price when both the live column and a real
    # (non-absent) compiled value exist. gpt-5.5-pro's compiled cached-input
    # value is deliberately priced at the full input rate (recorded as
    # absent on the page, per D-15) — skip the comparison for that row rather
    # than false-flagging it against a live column that may not exist either.
    if [ -n "${CACHED_INPUT_DOLLARS}" ] && [ -n "${CACHED_INPUT_COMPILED}" ] && [ "${CACHED_INPUT_COMPILED}" != "${INPUT_COMPILED}" ]; then
        CACHED_INPUT_LIVE_CENTS=$(awk "BEGIN { printf \"%.0f\", ${CACHED_INPUT_DOLLARS} * 100 }")
        if [ "${CACHED_INPUT_COMPILED}" != "${CACHED_INPUT_LIVE_CENTS}" ]; then
            DRIFT_LINES="${DRIFT_LINES}DRIFT: ${MODEL} cachedInput ${CACHED_INPUT_COMPILED} cents/MTok compiled vs ${CACHED_INPUT_LIVE_CENTS} cents/MTok live\n"
        fi
    fi
done <<< "${COMPILED_MODELS}"

# ---------------------------------------------------------------------------
# Step 4: Check for NEW SIBLINGS in the tracked model family that are missing
# from the table.
# ---------------------------------------------------------------------------
# Unlike the Anthropic pricing page (which lists only current models, so its
# sibling script scans the whole page), OpenAI's page lists the ENTIRE
# historical catalog alongside current models — gpt-3.5-turbo, gpt-4-0613,
# davinci-002, dozens of dated snapshots, etc. D-15 deliberately scopes the
# compiled table to the gpt-5.4/5.5/5.6 family RESEARCH identified as the
# cheap-tier dispatch candidates (see package doc); scanning the WHOLE
# catalog for "missing from table" would permanently red this weekly job on
# ~80 models we never intended to track, training operators to ignore it
# (verified live 2026-08-08: the unscoped scan flagged every legacy/other-
# family model on the page). Restrict the scan to the SAME family prefixes
# already present in the compiled table, so this step only fires on a
# genuinely new sibling within the tracked family (e.g. a new gpt-5.6-*
# tier), not on OpenAI's unrelated history.
FAMILY_PREFIX_PATTERN=$(printf '%s' "${COMPILED_MODELS}" | sed -E 's/^(gpt-[0-9]+\.[0-9]+).*/\1/' | sort -u | paste -sd '|' -)
LIVE_MODELS=$(grep -E '^\|' "${PRICING_TMP}" | grep '\$' | grep -viE 'deprecated|retired|legacy' | grep -oE 'gpt-[a-z0-9.-]+' | grep -E "^(${FAMILY_PREFIX_PATTERN})" | sort -u || true)

while IFS= read -r LIVE_MODEL; do
    # Only check models that look like real versioned model IDs (must contain a digit).
    if ! printf '%s' "${LIVE_MODEL}" | grep -qE '[0-9]'; then
        continue
    fi
    # Skip if already in compiled models.
    if printf '%s' "${COMPILED_MODELS}" | grep -qx "${LIVE_MODEL}"; then
        continue
    fi
    DRIFT_LINES="${DRIFT_LINES}DRIFT: ${LIVE_MODEL} input — model present on live page but missing from compiled table\n"
    DRIFT_LINES="${DRIFT_LINES}DRIFT: ${LIVE_MODEL} output — model present on live page but missing from compiled table\n"
done <<< "${LIVE_MODELS}"

# ---------------------------------------------------------------------------
# Cleanup temp file
# ---------------------------------------------------------------------------
rm -f "${PRICING_TMP}"

# ---------------------------------------------------------------------------
# Step 5: Report results
# ---------------------------------------------------------------------------
if [ -n "${PARSE_ERRORS}" ]; then
    printf "PARSE ERRORS (exit 1 — page or file format may have changed):\n"
    printf '%b' "${PARSE_ERRORS}"
    exit 1
fi

if [ -n "${DRIFT_LINES}" ]; then
    printf "OpenAI pricing drift detected between compiled table and live page:\n"
    printf "  %-40s  %-12s  %-12s\n" "MODEL + DIMENSION" "TABLE" "LIVE"
    printf "  %-40s  %-12s  %-12s\n" "---" "---" "---"
    printf '%b' "${DRIFT_LINES}" | while IFS= read -r LINE; do
        [ -z "${LINE}" ] && continue
        # Parse "DRIFT: MODEL DIMENSION TABLE_CENTS cents/MTok compiled vs LIVE_CENTS cents/MTok live"
        # or "DRIFT: MODEL DIMENSION — model present on live page but missing from compiled table"
        MODEL_DIM=$(printf '%s' "${LINE}" | sed 's/^DRIFT: //' | sed 's/ [0-9].*//' | sed 's/ —.*//')
        if printf '%s' "${LINE}" | grep -q 'missing from compiled table'; then
            printf "  %-40s  %-12s  %-12s\n" "${MODEL_DIM}" "(missing)" "present"
        else
            TABLE_VAL=$(printf '%s' "${LINE}" | grep -oE '[0-9]+ cents/MTok compiled' | grep -oE '^[0-9]+')
            LIVE_VAL=$(printf '%s' "${LINE}" | grep -oE '[0-9]+ cents/MTok live' | grep -oE '^[0-9]+')
            printf "  %-40s  %-12s  %-12s\n" "${MODEL_DIM}" "${TABLE_VAL}" "${LIVE_VAL}"
        fi
    done
    printf "\nTo fix: update internal/pricing/pricing.go with the values above.\n"
    printf "See: ./hack/check-pricing-drift-openai.sh (D-15) and .github/workflows/pricing-drift.yaml\n"
    exit 1
fi

printf "no pricing drift detected — compiled table matches %s\n" "${PRICING_URL}"
exit 0
