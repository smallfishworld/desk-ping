"""Run an extracted gateway package via its launcher in a disposable directory."""
import argparse
import hashlib
import json
import os
import re
import sqlite3
import subprocess
import tarfile
import tempfile
import time
import urllib.request
import zipfile
from contextlib import closing, contextmanager
from pathlib import Path


@contextmanager
def disposable_dir():
    temp = tempfile.TemporaryDirectory(prefix="deskping smoke ")
    try:
        yield Path(temp.name)
    finally:
        # Windows can hold executable/SQLite handles briefly after terminating the isolated test tree.
        for attempt in range(50):
            try:
                temp.cleanup()
                break
            except PermissionError:
                if os.name != "nt" or attempt == 49:
                    raise
                time.sleep(0.1)


def smoke(archive):
    windows = archive.suffix == ".zip"
    if windows != (os.name == "nt"):
        raise ValueError("Run the package on its native OS")
    expected_sha = Path(str(archive) + ".sha256").read_text().split()[0]
    with archive.open("rb") as stream:
        assert hashlib.file_digest(stream, "sha256").hexdigest() == expected_sha

    with disposable_dir() as work:
        if windows:
            with zipfile.ZipFile(archive) as package:
                package.extractall(work)
        else:
            with tarfile.open(archive) as package:
                package.extractall(work, filter="data")
        root, = work.iterdir()
        manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
        assert manifest["candidate"] is True and manifest["component"] == "gateway"
        for relative, digest in manifest["files"].items():
            with (root / relative).open("rb") as stream:
                assert hashlib.file_digest(stream, "sha256").hexdigest() == digest, relative

        config = {"host": "127.0.0.1", "port": 0, "adminPort": 0,
                  "adminKey": "fixture-admin-key"}
        (root / "config.json").write_text(json.dumps(config), encoding="utf-8")
        env = {k: v for k, v in os.environ.items() if not k.startswith("DESKPING_") and k not in ("NODE_OPTIONS", "NODE_PATH")}
        env["DESKPING_TEST_EPHEMERAL"] = "1"
        if windows:
            system32 = Path(os.environ["SystemRoot"]) / "System32"
            env["PATH"] = str(system32)
            runtime = root / "runtime" / "node.exe"
            identity = subprocess.check_output([runtime, "-p", "process.arch+' '+process.version"], env=env, text=True).strip()
            expected = "ia32" if manifest["arch"] == "x86" else "x64"
            assert identity == expected + " v22.24.0", identity
            command = [system32 / "cmd.exe", "/d", "/c", "call", root / "start.cmd"]
        else:
            assert not (root / "runtime").exists()
            identity = subprocess.check_output(["node", "-p", "process.arch+' '+process.version"], env=env, text=True).strip()
            env["HOME"] = str(work)
            command = [root / "start.sh"]
        with (work / "gateway.log").open("wb") as log_file:
            # Start outside the archive to check launcher working-directory handling.
            proc = subprocess.Popen(command, cwd=work, stdout=log_file, stderr=subprocess.STDOUT, env=env)
            try:
                for i in range(120):
                    log = (work / "gateway.log").read_text(encoding="utf-8", errors="replace")
                    match = re.search(r"API/WS=127\.0\.0\.1:(\d+)，管理界面=127\.0\.0\.1:(\d+)", log)
                    if match or proc.poll() is not None:
                        break
                    time.sleep(0.1)
                assert match, log
                opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
                api_base = "http://127.0.0.1:" + match.group(1)
                admin_base = "http://127.0.0.1:" + match.group(2)
                with opener.open(api_base + "/healthz", timeout=5) as res:
                    assert json.load(res)["ok"] is True
                create = urllib.request.Request(admin_base + "/api/v1/admin/apps",
                    data=b'{"action":"create","id":"fixture"}',
                    headers={"Content-Type":"application/json","X-Admin-Key":"fixture-admin-key"})
                with opener.open(create, timeout=5) as res:
                    key = json.load(res)["key"]
                    assert len(key) == 43
                push = urllib.request.Request(api_base + "/api/v1/notify",
                    data=b'{"items":[{"receiverUid":"fixture","title":"fixture smoke"}]}',
                    headers={"Content-Type":"application/json","X-API-Key":key})
                with opener.open(push, timeout=5) as res:
                    assert json.load(res)["rejected"] == []
                data_root = root if windows else work / ".config" / "deskping"
                assert windows or not (root / "data").exists()
                with closing(sqlite3.connect(data_root / "data" / "desk-ping.db")) as conn:
                    assert conn.execute("SELECT title FROM messages").fetchall() == [("fixture smoke",)]
                print(f"{manifest['sourceCommit']}: {identity}; launcher, health, notify and SQLite passed")
            finally:
                if proc.poll() is None:
                    if windows:
                        result = subprocess.run([system32 / "taskkill.exe", "/pid", str(proc.pid), "/t", "/f"],
                                                capture_output=True, text=True)
                        if result.returncode != 0 and proc.poll() is None:
                            raise RuntimeError(result.stderr or result.stdout)
                    else:
                        proc.terminate()
                    proc.wait(timeout=10)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    smoke(parser.parse_args().archive.resolve())
