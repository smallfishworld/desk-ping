"""Assemble release files only from verified, same-commit workflow outputs."""
import hashlib
import json
import re
import shutil
import subprocess
import sys
import tarfile
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def verify(files, arch, commit, field):
    manifest = json.loads(files["manifest.json"])
    if manifest["sourceCommit"] != commit or manifest["arch"] != arch:
        raise ValueError("mismatched source commit or architecture")
    hashes = manifest[field]
    if set(files) - {"manifest.json", "SHA256SUMS.txt"} != set(hashes):
        raise ValueError("unexpected package contents")
    for path, expected in hashes.items():
        if sha(files[path]) != expected:
            raise ValueError(f"bad digest: {path}")


def main(inputs, out):
    version = (ROOT / ".github/preview-version").read_text().strip()
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(-preview\.[1-9][0-9]*)?", version):
        raise ValueError("expected vX.Y.Z or vX.Y.Z-preview.N")
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    out.mkdir(parents=True, exist_ok=False)
    for platform in ("windows-x64", "windows-x86", "linux-x64"):
        os_name, arch = platform.split("-")
        stem = f"DeskPing-{version}-gateway-{platform}"
        folder = f"DeskPing-gateway-{platform}"
        package = inputs / ("portable-candidate-gateway-" + platform) / (stem + (".zip" if os_name == "windows" else ".tar.gz"))
        if sha(package.read_bytes()) != Path(str(package) + ".sha256").read_text().split()[0]:
            raise ValueError("archive digest mismatch")
        if os_name == "linux":
            with tarfile.open(package) as tar:
                files = {p.name.removeprefix(folder + "/"): tar.extractfile(p).read() for p in tar if p.isfile()}
            verify(files, arch, commit, "files")
            shutil.copyfile(package, out / package.name)
            continue
        with zipfile.ZipFile(package) as z:
            files = {p.removeprefix(folder + "/"): z.read(p) for p in z.namelist() if not p.endswith("/")}
        verify(files, arch, commit, "files")
        pair = inputs / ("DeskPing-Configurator-" + arch)
        client = {p.name: p.read_bytes() for p in pair.iterdir() if p.is_file()}
        verify(client, arch, commit, "sha256")
        if not {"DeskPingConfigurator.exe", "DeskPingNative.exe"} <= client.keys():
            raise ValueError("incomplete client pair")
        for kind in ("Windows", "Client-Windows"):
            name = f"DeskPing-{version}-{kind}-{arch}"
            folder = f"DeskPing-{kind}-{arch}"
            with zipfile.ZipFile(out / (name + ".zip"), "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
                if kind == "Windows":
                    for path, data in files.items():
                        z.writestr(f"{folder}/Gateway/{path}", data)
                for path, data in client.items():
                    z.writestr(f"{folder}/Client/{path}", data)
                z.write(ROOT / "docs/team-guide.md", folder + "/Team-Guide.md")
                z.write(ROOT / "docs/preview.md", folder + "/START-HERE.md")
    packages = sorted(out.iterdir())
    if len(packages) != 5:
        raise ValueError("release set incomplete")
    (out / "SHA256SUMS.txt").write_text("".join(f"{sha(p.read_bytes())}  {p.name}\n" for p in packages), encoding="ascii")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
