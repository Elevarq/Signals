# Signals — clean development-environment policy

Prepared 2026-12-12 under #888. Objective: eliminate obsolete active
development environments as a source of future release errors. `main` is the
single permanent line; every other ref is temporary and disposable.

This complements the global Elevarq issue-first / worktree-root rules; it does
not weaken them.

## 1. Start every session from verified authoritative `main`

Before any edit, a new agent session MUST establish that it is on current,
authoritative `main` — never a stale, detached, or divergent local state:

```sh
cd ~/Projects/Signals
git fetch origin --prune --tags
# authoritative HEAD must equal the remote tip, byte for byte:
test "$(git rev-parse main)" = "$(git rev-parse origin/main)" \
  || { echo "local main is STALE/DIVERGED — reset before working"; exit 1; }
```

- If `main` is behind: `git switch main && git merge --ff-only origin/main`.
- If `main` has diverged (local commits): do NOT work on it — those commits
  belong on a temporary issue branch; investigate before resetting.
- The primary clone's `main` is a read reference, not a work surface. A
  pre-commit hook already refuses commits made directly in the primary clone.

## 2. Work only on temporary, per-issue branches off `origin/main`

- One issue -> one branch -> one worktree, created with the blessed helper so
  it lands in the canonical root:
  ```sh
  ~/worktrees/new-worktree.sh Signals <issue-number>-<slug> origin/main
  ```
- Branch naming: `<issue>-<slug>` or `feat/<issue>-<slug>` / `fix/<issue>-<slug>`.
  The issue number is load-bearing (issue-first change control).
- Always branch from freshly fetched `origin/main` — never from another
  temporary branch, never from a `poc/*` or divergent line (none exist after
  the #888 retirement; do not recreate them).
- No shared branches between agents; no long-lived integration branches.

## 3. Worktrees: canonical root only, removed when done

- All worktrees live under `~/worktrees/Signals/<branch>` (hard-guarded). Never
  a sibling in `~/Projects`, never `/tmp`.
- A worktree is disposable scaffolding: its committed work lives in the branch
  ref (and, until merged, should be pushed). Remove it the moment the branch is
  merged or abandoned: `git worktree remove ~/worktrees/Signals/<branch>`.
- Do not accumulate worktrees. The #888 retirement clears the current backlog
  (25 clean worktrees); keep it near zero thereafter.

## 4. Branch lifecycle ends at merge

- PRs merge via squash on green; `delete_branch_on_merge: true` removes the
  remote branch automatically (verified live). Delete the matching local branch
  and worktree too — do not leave `[gone]`-tracking locals piling up (the #888
  retirement prunes the current 160 squash-residue locals; 27 with genuine
  unmerged work are preserved for explicit disposition).
- Never push work to `main` directly. Never force-push shared refs.

## 5. Push unfinished work; do not strand it locally

- A local-only branch with unmerged commits is invisible to everyone and is
  lost if the clone is wiped. Push WIP to its issue branch (or attach a patch to
  the issue). The #888 audit found 27 local branches carrying 1-17 unmerged
  commits on no remote — exactly the stranded state this rule prevents.
- `git stash` is not durable storage; land it on a branch.

## 6. Release staging is gated on authorized `main` (see #987)

- Release artifacts are cut only from the authoritative `main` line, at an
  **independently authorized exact source SHA**. Main-ancestry/lineage alone is
  insufficient (that is the gap #987 closes): staging must assert authoritative
  branch + authorized exact SHA + `checkout == authorized SHA`, with separation
  of duties (the authorizer is not the dispatcher).
- Do not dispatch `release-staged.yml` from any non-`main` ref. The obsolete
  `poc/*` lines that previously satisfied the lineage baseline are retired under
  #888 precisely so they cannot seed a wrong-branch release.

## 7. Steady-state invariant

After the #888 retirement and under this policy:

- exactly one permanent remote branch: `main`;
- temporary issue branches + their worktrees exist only while their PR is open;
- no `poc/*` or divergent integration lines;
- all historical work recoverable from the verified backup bundle.

Recommended home for this policy: land it in-repo (e.g. `CONTRIBUTING.md` or
`docs/development.md`) via the normal issue -> branch -> PR flow so it is
versioned with the code it governs.
