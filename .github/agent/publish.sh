#!/usr/bin/env bash
# Opens a pull request from the agent's patches, or comments if there are none.
# Runs with write access, so it must never execute anything from the patches.
set -euo pipefail
out=$1
notes="$out/pr.md"
body="$(mktemp)"

comment() { gh issue comment "$ISSUE" --body-file "$body"; }

if [ "$HAS_CHANGES" != true ]; then
  {
    echo "The agent finished without changing anything. [See the log]($RUN_URL)."
    if [ -s "$notes" ]; then echo; head -c 50000 "$notes"; fi
  } > "$body"
  comment
  exit 0
fi

git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
base="$(git rev-parse HEAD)"
git switch --quiet --create "$BRANCH"
git am --quiet "$out"/patches/*.patch

if [ -n "$(git log --format= --name-only "$base"..HEAD -- .github)" ]; then
  echo "The agent tried to change files under \`.github/\`, so nothing was pushed. [See the log]($RUN_URL)." > "$body"
  comment
  exit 1
fi

git push --quiet origin "HEAD:refs/heads/$BRANCH"

title=""
if [ -s "$notes" ]; then title="$(head -n 1 "$notes" | sed 's/^#* *//' | cut -c 1-200)"; fi
title="${title:-Resolve issue #$ISSUE}"

draft=()
if [ "$CHECKS" = success ]; then
  result="passed"
else
  result="**failed**, so this is a draft"
  draft=(--draft)
fi
{
  echo "Closes #$ISSUE"
  echo
  echo "- Full test run after the agent finished: $result"
  echo "- [Log with the agent's reasoning, commands and test output]($RUN_URL)"
  echo
  if [ -s "$notes" ]; then tail -n +2 "$notes" | head -c 50000 || true; else echo "The agent did not write a description."; fi
} > "$body"

if url="$(gh pr create --base "$DEFAULT_BRANCH" --head "$BRANCH" --title "$title" --body-file "$body" "${draft[@]}")"; then
  echo "Pull request ready for review: $url" > "$body"
  comment
else
  {
    echo "The changes are on branch \`$BRANCH\`, but the pull request could not be opened."
    echo "Check that Settings > Actions > General allows GitHub Actions to create pull requests."
    echo "[Open it by hand](https://github.com/$GH_REPO/compare/$DEFAULT_BRANCH...$BRANCH?expand=1)."
  } > "$body"
  comment
  exit 1
fi
