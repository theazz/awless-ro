# awless-ro v0.7.0

JSON output from every command, listings that survive partly denied permissions, and an OS column for instances.

**Breaking:** `sync` exits 1 when nothing could be synced, as with expired credentials;
scripts that expected 0 there must handle 1. (#106, thanks @alfaha and @Supesharisuto)

**Breaking:** `show` exits 1 when the resource is gone after the refresh; scripts that
expected 0 there must handle 1. (#106, thanks @alfaha and @Supesharisuto)

**Breaking:** `list --ids --format json` prints a JSON array instead of one id per line;
drop `--format json` to keep the lines. (#106, thanks @alfaha and @Supesharisuto)

**Breaking:** JSON output withholds `UserData`, as the table does; get it with
`show <id> --values-for UserData`. (#106)

### Added

- `--format json` on every command but `ssh`, with only JSON on stdout; `tail` prints one
  object per line. (#106, thanks @alfaha and @Supesharisuto)
- `list --filter` accepts any property a resource carries, not only the printed columns.
  (#90, thanks @babyhuey)
- `list instances` shows the platform AWS reports (`Linux/UNIX`, `Windows`, ...) in an
  `OS` column. (#95, thanks @codeafridi)
- `ssh --no-guess-user` tries only the user given as `USER@` or derived from the image.
  (#94, thanks @codeafridi)

### Changed

- `--format` is a global flag; commands other than `list` refuse a format they cannot
  print. (#106, thanks @alfaha and @Supesharisuto)
- Prompts (MFA code, first-run region, `config set`) go to stderr, and `sync` names the
  services it could not read there without `-v`. (#106, thanks @alfaha and @Supesharisuto)
- Firewall rules, routes, grants and `list <service> --format json` print in a fixed
  order. (#106, thanks @alfaha and @Supesharisuto)
- `inspect -i port_scanner` shows who can reach each port (CIDRs, security groups, prefix
  lists), in a stable order. (#96, thanks @codeafridi)
- `list kmskeys` warns once, naming the keys it could not describe. (#92, thanks @babyhuey)
- `ssh -i` no longer loads DSA keys; use an ed25519 or RSA key instead. (#103)

### Fixed

- A denied per-item call no longer fails `sync` or `list` for queues, tables and access
  keys; one warning names the denied items. (#87, #92, thanks @babyhuey)
- `show` says when a missing resource may be absent because its service is not synced,
  and how to turn sync on. (#89, thanks @babyhuey)
- Security group rules include prefix-list sources; re-run `sync` to pick them up.
  (#96, thanks @codeafridi)
- `list <service>` tables no longer print `UserData` in full. (#106)
- JSON output prints an empty list as `[]` instead of `null`, and a float that is not a
  number as `null` instead of failing. (#106, thanks @alfaha and @Supesharisuto)
