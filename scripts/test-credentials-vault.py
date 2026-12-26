#!/usr/bin/env python3
"""Self-contained tests for the locked credential vault (scripts/credentials.sh).

Usage:
  python3 scripts/test-credentials-vault.py

Uses temporary CREDENTIALS_DIRs under /tmp and the user's kernel keyring
(keys are scoped by the vault path hash and locked/cleaned at the end).
Interactions that require a TTY (init/unlock/migrate) are driven through a
PTY so the real interactive path is exercised. Never prints secret values.

Exit: 0 PASS · 1 FAIL (final line is CREDENTIALS VAULT TEST: PASS|FAIL)
"""
from __future__ import annotations

import os
import pty
import select
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SCRIPT = str(ROOT / "scripts" / "credentials.sh")
RESULTS: list[tuple[str, bool, str]] = []


def check(name: str, cond: bool, extra: str = "") -> None:
    RESULTS.append((name, bool(cond), extra))
    print(("PASS" if cond else "FAIL"), name, ("" if cond else extra))


def run(args: list[str], env: dict[str, str], inp: str | None = None, timeout: int = 25):
    p = subprocess.run(
        [SCRIPT, *args], input=inp, text=True, capture_output=True, env=env, timeout=timeout
    )
    return p.returncode, p.stdout, p.stderr


def run_pty(args: list[str], lines: list[str], env: dict[str, str], timeout: int = 30):
    master, slave = pty.openpty()
    p = subprocess.Popen(
        [SCRIPT, *args], stdin=slave, stdout=slave, stderr=slave, env=env, close_fds=True
    )
    os.close(slave)
    if lines:
        os.write(master, ("\n".join(lines) + "\n").encode())
    data = b""
    end = time.time() + timeout
    while True:
        if select.select([master], [], [], 0.2)[0]:
            try:
                chunk = os.read(master, 4096)
            except OSError:
                break
            if not chunk:
                break
            data += chunk
        if p.poll() is not None:
            break
        if time.time() > end:
            p.kill()
            break
    rc = p.wait()
    os.close(master)
    return rc, data.decode("utf-8", "replace")


def mode(path: str) -> int:
    return os.stat(path).st_mode & 0o777


def main() -> int:
    tmp = tempfile.mkdtemp(prefix="/tmp/credtest-")
    tmp3 = tempfile.mkdtemp(prefix="/tmp/credtest-migrate-")
    env = os.environ.copy()
    env["CREDENTIALS_DIR"] = tmp
    env["CREDENTIALS_TTL"] = "600"
    imp = os.path.join(tempfile.gettempdir(), "credtest-import.txt")
    exp = os.path.join(tempfile.gettempdir(), "credtest-out.env")
    try:
        # init empty vault via PTY; non-TTY must refuse
        rc, out = run_pty(["init"], ["testpass123", "testpass123"], env)
        check("init rc=0", rc == 0, out)
        check(
            "init verifier created mode 600",
            os.path.exists(os.path.join(tmp, ".vault-check.gpg"))
            and mode(os.path.join(tmp, ".vault-check.gpg")) == 0o600,
        )
        rc, out, err = run(["status"], env)
        check(
            "status locked after init",
            rc == 0 and "initialized: yes" in out and "locked: yes" in out,
            out + err,
        )
        tmp2 = tempfile.mkdtemp(prefix="/tmp/credtest-nontty-")
        env2 = env.copy()
        env2["CREDENTIALS_DIR"] = tmp2
        rc, out, err = run(["init"], env2, inp="x\nx\n")
        check("init refuses non-tty", rc != 0 and "interactive terminal" in err, err)
        shutil.rmtree(tmp2, ignore_errors=True)

        rc, out, err = run(["set", "FOO"], env, inp="bar")
        check("set locked fails with unlock instruction", rc != 0 and "locked" in err and "unlock" in err, err)

        rc, out = run_pty(["unlock", "--ttl", "2m"], ["wrongpass123"], env)
        check("unlock wrong pass fails", rc != 0 and "wrong passphrase" in out, out)
        rc, out = run_pty(["unlock", "--ttl", "2m"], ["testpass123"], env)
        check("unlock correct pass", rc == 0 and "vault unlocked for 120s" in out, out)
        rc, out, err = run(["status"], env)
        check("status unlocked", rc == 0 and "locked: no" in out and "secrets: 0" in out, out + err)

        rc, out, err = run(["set", "FOO"], env, inp="bar")
        check("set FOO ok and value not echoed", rc == 0 and "stored:" in out and "bar" not in out, out + err)
        rc, out, err = run(["get", "FOO"], env)
        check("get FOO exact", rc == 0 and out == "bar", repr(out) + err)
        rc, out, err = run(["get", "--optional", "NOPE"], env)
        check("get optional missing empty", rc == 0 and out == "", repr(out) + err)

        rc, out, err = run(["set", "MULTI"], env, inp="line1\nline2")
        check("set multiline", rc == 0, out + err)
        rc, out, err = run(["get", "MULTI"], env)
        check("get multiline exact", rc == 0 and out == "line1\nline2", repr(out) + err)

        with open(imp, "w") as fh:
            fh.write("A=1\n# c\nB=hello=world\nBAD NAME=x\n\n")
        rc, out, err = run(["import", imp], env)
        check("import ok", rc == 0 and "imported: 2" in out, out + err)
        rc, out, err = run(["get", "B"], env)
        check("import value", rc == 0 and out == "hello=world", repr(out) + err)

        rc, out, err = run(["export"], env)
        check(
            "export single-line keys, skips multiline",
            rc == 0 and "FOO=bar" in out and "A=1" in out and "MULTI" not in out,
            out + err,
        )
        rc, out, err = run(["export", exp], env)
        check(
            "export file mode 600",
            rc == 0 and mode(exp) == 0o600 and "FOO=bar" in open(exp).read(),
            out + err,
        )

        rc, out, err = run(["run", "FOO", "A=ALPHA", "--", "bash", "-c", 'printf "%s/%s" "$FOO" "$ALPHA"'], env)
        check("run env injection", rc == 0 and out == "bar/1", repr(out) + "+" + err)
        rc, out, err = run(["run", "FOO", "--", "sh", "-c", "exit 7"], env)
        check("run propagates exit code", rc == 7, str(rc) + err)

        rc, out, err = run(["list"], env)
        check("list keys", rc == 0 and set(out.split()) == {"FOO", "MULTI", "A", "B"}, out + err)
        rc, out, err = run(["lock"], env)
        check("lock ok", rc == 0 and "locked" in out, out + err)
        rc, out, err = run(["get", "FOO"], env)
        check("get after lock fails", rc != 0 and "locked" in err, err)
        rc, out, err = run(["list"], env)
        check("list works while locked", rc == 0 and "FOO" in out.split(), out + err)
        rc, out, err = run(["path", "FOO"], env)
        check("path key refused", rc != 0 and "no plaintext path" in err, err)
        rc, out, err = run(["delete", "NOPE"], env)
        check("delete while locked fails", rc != 0 and "locked" in err, err)

        rc, out = run_pty(["unlock", "--ttl", "60"], ["testpass123"], env)
        check("unlock 60s", rc == 0, out)
        rc, out, err = run(["delete", "A"], env)
        check("delete A", rc == 0 and "deleted:" in out, out + err)
        rc, out, err = run(["get", "A"], env)
        check("get deleted fails", rc != 0 and "no such key" in err, err)
        rc, out, err = run(["lock"], env)
        check("final lock", rc == 0, out)

        files = [f for f in os.listdir(tmp) if os.path.isfile(os.path.join(tmp, f))]
        check("all vault files mode 600", all(mode(os.path.join(tmp, f)) == 0o600 for f in files), str(files))
        check("only .gpg files remain", all(f.endswith(".gpg") for f in files), str(files))

        # migrate plaintext store via PTY (new vault passphrase)
        env3 = env.copy()
        env3["CREDENTIALS_DIR"] = tmp3
        open(os.path.join(tmp3, "ONE"), "w").write("val-one")
        open(os.path.join(tmp3, "TWO"), "w").write("val-two\n")
        open(os.path.join(tmp3, "AUTHELIA_TOTP_QR.png"), "wb").write(b"\x89PNG\r\n\x1a\nlegacy-binary")
        open(os.path.join(tmp3, ".hidden"), "w").write("ignore")
        rc, out = run_pty(["migrate"], ["migratepass123", "migratepass123"], env3)
        check("migrate rc=0", rc == 0 and "migrated 3 secrets" in out, out)
        for name in ("ONE", "TWO", "AUTHELIA_TOTP_QR.png"):
            check(
                f"migrate removed plaintext {name}",
                not os.path.exists(os.path.join(tmp3, name))
                and os.path.exists(os.path.join(tmp3, name + ".gpg")),
            )
        check("migrate leaves hidden files untouched", os.path.exists(os.path.join(tmp3, ".hidden")))

        rc, out = run_pty(["unlock", "--ttl", "60"], ["migratepass123"], env3)
        check("unlock migrated vault", rc == 0, out)
        rc, out, err = run(["get", "ONE"], env3)
        check("migrated get ONE", rc == 0 and out == "val-one", repr(out) + err)
        rc, out, err = run(["get", "TWO"], env3)
        check("migrated get TWO preserves trailing newline", rc == 0 and out == "val-two\n", repr(out) + err)
        rc, out, err = run(["lock"], env3)
        check("migrate lock", rc == 0, out)
    finally:
        for d, e in ((tmp, env), (tmp3, env if "env3" not in locals() else env3)):
            try:
                run(["lock"], e)
            except Exception:
                pass
            shutil.rmtree(d, ignore_errors=True)
        for f in (imp, exp):
            try:
                os.unlink(f)
            except FileNotFoundError:
                pass

    failed = [r for r in RESULTS if not r[1]]
    print(f"RESULT: {len(RESULTS) - len(failed)} passed, {len(failed)} failed")
    if failed:
        print("FAILURES:", ", ".join(r[0] for r in failed))
        print("CREDENTIALS VAULT TEST: FAIL (exit 1)")
        return 1
    print("CREDENTIALS VAULT TEST: PASS")
    return 0


if __name__ == "__main__":
    sys.exit(main())
