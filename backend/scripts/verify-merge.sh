#!/usr/bin/env bash
# Verify a public Gitea merge. Only --register writes a contribution.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${GITEA:?set the registered Gitea site URL}"

register=false
if [[ $# == 1 && $1 == --register ]]; then
    register=true
elif (( $# )); then
    echo "Usage: verify-merge.sh [--register]" >&2
    exit 1
fi

decision=$(psql -XqAt -v ON_ERROR_STOP=1 "${LAB_DB:?use an isolated database}" \
    -v id="${DECISION_ID:?}" -v register="$register" <<'SQL'
SELECT p.gitea_owner,p.name,p.gitea_repository_id,d.pr_number,d.head_sha,d.recipient_id
FROM reward_decisions d JOIN projects p USING(project_id)
WHERE d.decision_id=:'id' AND p.gitea_repository_id IS NOT NULL
  AND (d.status='merging' OR (:'register'::boolean
       AND d.status IN ('merged','no_reward','submitted','retry','confirmed')));
SQL
)
if [[ -z $decision ]]; then
    echo "No eligible decision with a registered repository." >&2
    exit 1
fi
IFS='|' read -r owner name repo_id pr head author <<< "$decision"
repo="${GITEA%/}/api/v1/repos/$owner/$name"
read_gitea() {
    curl -qfsS --max-time 15 -- "$repo$1"
}

branch=$(read_gitea "" | jq -er --arg id "$repo_id" \
    'select((.id|tostring)==$id) | .default_branch | strings | select(length>0)') || {
    echo "Cannot verify the registered repository and default branch." >&2
    exit 1
}
pull=$(read_gitea "/pulls/$pr")
merge=$(jq -er --arg pr "$pr" --arg author "$author" --arg head "$head" \
    --arg branch "$branch" --arg repo "$repo_id" '
    select(.merged == true and (.number|tostring)==$pr and (.user.id|tostring)==$author
        and ($head|length)>0 and .head.sha==$head and .base.ref==$branch and (.base.repo.id|tostring)==$repo)
    | .merge_commit_sha | strings | select(test("^[0-9A-Fa-f]{40}([0-9A-Fa-f]{24})?$"))
' <<< "$pull") || {
    echo "PR does not match the reviewed decision or is not merged." >&2
    exit 1
}
if ! read_gitea "/git/commits/$merge" | jq -e --arg sha "$merge" '.sha == $sha' >/dev/null; then
    echo "Cannot verify the merge commit in the registered repository." >&2
    exit 1
fi

key=$(REPO_ID="$repo_id" DEFAULT_BRANCH="$branch" go run ./cmd/merge-key <<< "$pull")
if [[ $register == true ]]; then
    result=$(psql -XqAt -v ON_ERROR_STOP=1 "$LAB_DB" \
        -v id="$DECISION_ID" -v repo="$repo_id" -v pr="$pr" -v author="$author" \
        -v head="$head" -v merge="$merge" -v key="$key" \
        -f scripts/register-contribution.sql)
    if [[ -z $result ]]; then
        echo "Decision changed or merge evidence conflicts. Review the original contribution." >&2
        exit 1
    fi
    if [[ $result != replay ]]; then
        printf '%s\n' "$result"
    fi
    exit 0
fi

printf 'DECISION_ID=%s\nHEAD_SHA=%s\nAUTHOR_ID=%s\nMERGE_SHA=%s\nKEY_HEX=%s\n' \
    "$DECISION_ID" "$head" "$author" "$merge" "$key"
