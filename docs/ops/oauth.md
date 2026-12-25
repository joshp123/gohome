# OAuth operations

Tado, Daikin and Weheat replace the refresh token each time it is used, so one running gohome owns
it: it writes each new token to the plugin's state file and mirrors it to the blob store. Each
plugin's `AGENTS.md` gives its sign-in command.

## Signing in

1. On the host, run `gohome oauth device --provider tado`, or `gohome oauth auth-code` for Daikin and
   Weheat. With `--json`, the address to open is printed on stderr first, and the result on stdout
   once the sign-in has finished.
2. If you ran it as root, `chown gohome:gohome` the state file: gohome refuses one it does not own.
3. Restart `gohome`. The running service keeps the old token in memory.

A copy of the new state is kept in `/tmp/gohome-oauth-<provider>-<timestamp>.json`. If saving
fails, retry with `gohome oauth persist --provider <id> --state <that file>`; `--cleanup` deletes the
copy once it is saved. `--state-path` and `--skip-blob` keep a trial sign-in away from the live state.

## State file

```json
{
  "schema_version": 1,
  "client_id": "...",
  "client_secret": "...",
  "refresh_token": "...",
  "scope": "..."
}
```

The bootstrap file that seeds it has the same keys; only `client_id` is required.

At start, gohome takes the refresh token from the state file, then from the blob store, then from the bootstrap
file. It stops at the first one that parses, even if the provider has revoked that token, so a new token in the
bootstrap file is ignored: sign in again instead. If a plugin's scope changes, it reports ERROR until you sign in
again.

## When it breaks

A revoked refresh token can sit behind an access token that still works, so a source can look healthy
until that expires. `gohome_oauth_token_valid` falls to 0 and gohome logs the refusal.
