## RULES

### Fleet parity (user, 2026-12-19)
- tuios has the same features and behaviour on every satellite host: lewis, max, m1. A change is not done until all three run the same commit and the same `~/.config/tuios/config.toml` (compare with sha256sum). monty and pixel get the same build; neither is a daily driver.
- lewis's `config.toml` is the source of truth. Edit it there, then copy it to max and m1 and run `tuios config apply` on each from outside a pane.
- Builds are made on monty from this checkout: x86_64 for monty and lewis (`~/.local/bin/tuios`), linux/arm64 for max and m1 (`/usr/local/bin/tuios`, owned by root, mode 755, or the daemon refuses it). pixel builds natively in Termux from `~/src/tuios`.
- Stamp builds `-X main.version=dev+<12 chars of the commit>` with the full hash in `main.commit`. A version of the form `0.13.3+name` compares equal to every other, so open clients never follow the daemon to it.
- `scripts/fleet-deploy.sh` does the next three steps for every host, or for the hosts named. By hand: install by rename next to the destination, then `tuios daemon upgrade --binary <path>` as the user, never under sudo. It keeps every pane and the open clients re-exec onto the new build. Never restart a daemon to deploy.
- tuios is the harness around icarus: it may know about icarus directly (the serve URL in `~/.icarus/settings.json`, the ticket API).

### This fork
- `origin` is Nokodoko/tuios, `upstream` the original. Upstream moves fast, so branch from the fork's work, not from upstream main.
- Run `go vet ./internal/app/` and `go test ./internal/app/` (about three minutes) before a commit that touches the app. A live check goes in a scratch daemon under a throwaway `HOME` and `XDG_*` in tmux, never in the user's daemon.

<!-- icky:builtin-skills v1 -->
### Builtin skills (shipped in the icarus binary; seeded by icky)
- `/em --614|--jr|--ecco|--gov <task>` sends mail from a named account under the client-facing formatting policy (one spec → text/plain + text/html). Invoke the skill; never hand-roll a send or guess a sender. No flag = stop and ask.
- `/browse <task>` drives the agent-owned browser through the browser tools.
