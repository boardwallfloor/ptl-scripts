# scripts/ — shared workspace capabilities (`ptl-scripts`)

Shared tooling for the `/home/boardwallfloor/project/ptl` multi-repo workspace. Catalog-specific
scripts live in [`../online-catalog-template/scripts/README.md`](../online-catalog-template/scripts/README.md)
(catalog repo `online-catalog-template`), and faris observability config lives in
`../observability/` (`vps-infra` repo).

### Rules for agents

- Put shared reusable helpers (used by more than one repo: credentials, faris access) in this
  folder, make them executable (`chmod +x`), start with the proper shebang, and add a short
  header comment covering purpose, usage and requirements.
- Catalog-only scripts belong in `online-catalog-template/scripts/`; do not add new catalog
  scripts here.
- Register every new script in this README **and** in the capability table in the workspace root
  `AGENTS.md`.
- Never hardcode secrets; read them from `~/.config/catalog/secrets/` via `scripts/credentials.sh`
  or environment variables.

## Capability index

| Script | What it does | Typical use | Runs where |
| :--- | :--- | :--- | :--- |
| [`credentials.sh`](credentials.sh) | Passphrase-locked per-project credential vault (GPG-symmetric encrypted files under `~/.config/catalog/secrets/`): `init`, `migrate`, `unlock`, `lock`, `status`, `list`, `set`, `get`, `delete`, `import`, `export`, `run`, `path`, `help`. `unlock` caches the passphrase for a TTL; `run KEY[=ENV]... -- CMD` injects decrypted secrets into a process env. | `./scripts/credentials.sh unlock --ttl 15m` · `./scripts/credentials.sh set KEY` (hidden prompt) · `./scripts/credentials.sh export /tmp/catalog.env` · `./scripts/credentials.sh run KEY -- command` | Local/controller |
| [`test-credentials-vault.py`](test-credentials-vault.py) | Self-contained temp-dir tests for the locked credential vault (init/migrate/unlock TTL/lock/set/get/import/export/run/errors). Stdlib only. | `python3 scripts/test-credentials-vault.py` | Local |
| [`faris-tunnel.sh`](faris-tunnel.sh) | Easy loopback access to faris services: daemonized SSH ControlMaster (`ssh -fN`, never blocks) with named profiles `beszel` 8090, `kuma` 3001, `umami` 3000, `memos` 5230, `actual` 5006; `start [profile...]` (default all), `stop`, `status` (probes local HTTP), `list`; auto-uses `/tmp/opencode/ssh-agent.sock` if current agent has no identity; binds only 127.0.0.1 and prints credential-store hints without secrets. | `./scripts/faris-tunnel.sh start beszel` · `./scripts/faris-tunnel.sh start` · `./scripts/faris-tunnel.sh status` · `./scripts/faris-tunnel.sh stop` | Local workstation → faris |

Other repos in the workspace:

- Catalog scripts: [`../online-catalog-template/scripts/README.md`](../online-catalog-template/scripts/README.md)
- Catalog deployment: [`../online-catalog-template/ansible/README.md`](../online-catalog-template/ansible/README.md)
- Faris observability/infra: [`../observability/README.md`](../observability/README.md)
- News digest: [`../news-digest/README.md`](../news-digest/README.md)
- Blog POC: [`../blog-poc/README.md`](../blog-poc/README.md)
