# Renovate Merge

Review open Renovate PRs in this repository, summarize the changes, ask for approval, wait for all CI checks to pass, then merge the approved PRs.

## Steps

1. **List open Renovate PRs**

Run the following to list PRs ordered by size label from smallest to largest (XS → S → M → L → XL):
```bash
GH_HOST=github.com gh pr list --state open --author "renovate[bot]" --repo cloudoperators/greenhouse --json number,title,labels,headRefName,createdAt | \
  jq 'def size_order: . as $l | ["XS","S","M","L","XL"] | index($l) // 99;
  sort_by(.labels | map(.name | select(startswith("size/"))) | first | ltrimstr("size/") | size_order) |
  .[] | [(.number | tostring), .title, (.labels | map(.name) | join(", ")), .headRefName] | @tsv'
```

If there are no open Renovate PRs, report that and stop.

2. **Review and summarize each PR**

For each open PR, fetch its details:
```
GH_HOST=github.com gh pr view <PR_NUMBER> --repo cloudoperators/greenhouse
```

Also fetch the diff to understand what changed:
```
GH_HOST=github.com gh pr diff <PR_NUMBER> --repo cloudoperators/greenhouse
```

Group the PRs by category (e.g. Go modules, GitHub Actions, tooling/lint, Kubernetes packages, Flux packages, major upgrades) and present a concise summary table with:
- PR number and title
- What is being updated (dependency name, old version → new version)
- Category (patch / minor / major)
- Any notable risks (e.g. major version bumps, breaking changes)

**GitHub Actions PRs — org allowlist check:**

If a PR updates any GitHub Actions (i.e. changes files under `.github/workflows/`), it requires a manual step before it can merge. The `cloudoperators` org restricts which actions are allowed by SHA — any new SHA that Renovate introduces must be added to the org allowlist at:

https://github.com/organizations/cloudoperators/settings/actions

To identify which new SHAs need to be added, extract them from the PR diff:
```bash
GH_HOST=github.com gh pr diff <PR_NUMBER> --repo cloudoperators/greenhouse | \
  grep "^+" | grep -oE '[a-zA-Z0-9_/-]+@[a-f0-9]{40}' | sort -u
```

Present the list of new SHAs to the user and say:

> "This PR updates GitHub Actions. Before it can merge, the following SHA(s) must be added to the org allowlist at https://github.com/organizations/cloudoperators/settings/actions — scroll to 'Allow specified actions and reusable workflows' and append them to the existing list, then click Save:
> ```
> <list of new SHAs>
> ```
> Let me know once you've added them and I'll re-run the checks."

After the user confirms they've updated the allowlist, re-run the checks:
```bash
GH_HOST=github.com gh pr checks <PR_NUMBER> --repo cloudoperators/greenhouse
```

If `startup_failure` errors are gone and all checks pass, proceed to merge. If they persist, the SHA was likely not saved correctly — ask the user to verify.

3. **Ask which PRs to process**

Ask the user which PRs they want to merge. Present the list and wait for the user to confirm specific PR numbers or say "all".

4. **For each selected PR: show diff, ask for confirmation, update if needed, wait for checks, then merge**

Process each PR one at a time in the following order:

**a) Show the diff and ask for confirmation**

Fetch and display the diff for the PR:
```bash
GH_HOST=github.com gh pr diff <PR_NUMBER> --repo cloudoperators/greenhouse
```

Present a concise summary of what changed (files modified, version bumps) and explicitly ask the user: "Do you want to approve and merge PR #<PR_NUMBER>?" Wait for the user to respond before proceeding.

- If the user says **"approve"** (or yes/merge): approve the PR and enable auto-merge (see steps b and c below).
- If the user says **"skip"** (or no/decline): skip to the next PR.

**b) Check if the PR needs updating (rebasing)**

```bash
GH_HOST=github.com gh pr view <PR_NUMBER> --repo cloudoperators/greenhouse --json mergeStateStatus,mergeable
```

If `mergeStateStatus` is `BEHIND` or `mergeable` is `CONFLICTING`, rebase the PR against the base branch by posting a rebase comment:
```bash
GH_HOST=github.com gh pr comment <PR_NUMBER> --repo cloudoperators/greenhouse --body "@renovate rebase"
```
Then wait 30 seconds and poll until the PR is no longer behind before continuing.

**c) Approve the PR and enable auto-merge**

First, approve the PR:
```bash
GH_HOST=github.com gh pr review <PR_NUMBER> --repo cloudoperators/greenhouse --approve
```

Then enable auto-merge so the PR merges automatically once all branch protection requirements are satisfied:
```bash
GH_HOST=github.com gh pr merge <PR_NUMBER> --repo cloudoperators/greenhouse --squash --auto
```

Then poll CI checks every 60 seconds to monitor progress. Report the final status once all checks reach a terminal state (`pass`, `skipping`, or `fail`):

```bash
while true; do
  STATUS=$(GH_HOST=github.com gh pr checks <PR_NUMBER> --repo cloudoperators/greenhouse 2>&1)
  PENDING=$(echo "$STATUS" | grep -cE "pending|in_progress" || true)
  FAILING=$(echo "$STATUS" | grep -cE "^[^\t]+\tfail" || true)
  echo "[$(date '+%H:%M:%S')] PR #<PR_NUMBER> — Pending/In-progress: $PENDING, Failing: $FAILING"
  if [ "$PENDING" -eq 0 ] && [ "$FAILING" -eq 0 ]; then
    echo "All checks passed — PR #<PR_NUMBER> will be merged automatically."
    break
  elif [ "$PENDING" -eq 0 ] && [ "$FAILING" -gt 0 ]; then
    echo "Some checks failed on PR #<PR_NUMBER>. Auto-merge will be blocked."
    echo "$STATUS" | grep -E "^[^\t]+\tfail"
    break
  fi
  sleep 60
done
```

If a PR has failing checks, report which checks failed.

5. **Final report**

After processing all approved PRs, summarize:
- Which PRs were successfully merged
- Which PRs were skipped due to failing checks
- Any PRs that were not approved by the user
