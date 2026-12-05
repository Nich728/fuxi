# ADR-0021: Deploy from GitHub Actions over SSH, with the key locked to one script

| | |
|---|---|
| **Status** | Accepted |
| **Date** | 2026-12-06 |
| **Related** | SYSTEM_DESIGN §13; ADR-0020 |

## Context

Production runs on one Oracle Cloud VM (ADR-0020). A release was `git pull` and `task prod:up` over SSH by hand, so a merged pull request reached users only when the owner remembered to log in. CI already runs on every push to `main`. The repository is public, so whatever triggers a deploy must not let a stranger's pull request run commands on the VM.

There are two common ways for a merge to reach a single server: the server **pulls** (a timer checks GitHub and deploys new commits), or CI **pushes** (a workflow connects to the server and deploys).

## Decision

**GitHub Actions pushes.** A `Deploy` workflow runs when the `CI` workflow completes successfully for a push to `main`, and can also be started by hand. It connects to the VM over SSH with a dedicated deploy key and passes the commit id that CI tested.

- **The key can only deploy.** In the VM's `authorized_keys` the key carries `command="…/autodeploy.sh"` with no PTY, port, agent or X11 forwarding, so whatever the connection asks for, the VM runs the deploy script and nothing else. The requested commit arrives in `SSH_ORIGINAL_COMMAND`; the script accepts only a full commit id that is on `origin/main`. A leaked key can, at worst, redeploy a commit already on `main`.
- **The secrets sit in a `production` environment** that only `main` may use: the private key, the VM's address, and the VM's host key (checked strictly, so the job can't be pointed at another machine). The workflow is triggered by `workflow_run`, which always runs the workflow file from `main`, never one from a pull request, and secrets are never given to pull requests from forks.
- **The script** (`deploy/production/autodeploy.sh`) takes a database backup, fast-forwards the checkout to the commit, runs `task prod:up` (which rebuilds, migrates and restarts) and checks health. If the new version doesn't come up healthy, it resets to the previous commit and starts that again. Deploys are serialised by a lock on the VM and by a workflow concurrency group. `task prod:deploy` runs the same script by hand.

## Alternatives considered

- **The VM pulls.** A systemd timer checks every few minutes whether `main` has a new commit with a passing CI run, and deploys it. No credential leaves the VM and SSH could be closed entirely, so it's the smaller attack surface. It was the first recommendation; the owner chose the push model to learn GitHub Actions and to see each release, with its log, in the Actions tab. The script is the same either way, so switching later only changes what calls it.
- **A self-hosted GitHub Actions runner on the VM.** No inbound SSH, but a runner executes whatever workflow it is given, which on a public repository is a known risk, and it costs memory on the VM all the time.
- **Build the image in Actions and pull it on the VM** (GitHub Container Registry, Arm runners). Faster releases on the VM and a tested image, but more moving parts. Worth it if builds on the VM become too slow.
- **SSH as an ordinary login key.** Simpler `authorized_keys`, but a leaked key would be a shell on the server.

## Consequences

- **Merging a pull request releases it**, a few minutes after CI passes, and each release is a run in the Actions tab with its log.
- **Port 22 stays open to the internet,** because GitHub's runners have no fixed addresses. Logins are key-only; the deploy key can only run the script.
- **Two places to update when the key is rotated:** the GitHub secret and `authorized_keys` on the VM. The private key exists only in GitHub.
- **Migrations can't be rolled back automatically.** A failed release puts the code back, but a migration that ran stays. The backup taken at the start of every deploy is the way back (`task prod:restore`). Migrations are tested up, down and up again in CI (`TestUpDownUp`).
- **Anyone who can merge to `main` can run code on the VM**, as with any deploy pipeline. Today that is only the owner.
