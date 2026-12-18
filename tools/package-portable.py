"""Build private acceptance archives. Never creates a tag or release."""
import argparse
import hashlib
import json
import shutil
import struct
import subprocess
import tarfile
import tempfile
import urllib.request
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
NODE = "22.24.0"
BETA = "0.1.0-beta.1"
NODE_SHA = {
    "x64": "4263b6f719b291ceec663d4416100e745429f3981e76eb97d362409e635e3366",
    "x86": "84d57b85e8e4feb8331359194863713979278f5d27e1c50a2cd9a83aacfb532d",
}
PE_MACHINE = {"x64": 0x8664, "x86": 0x014C}


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def check_pe(path, arch):
    with path.open("rb") as stream:
        if stream.read(2) != b"MZ":
            raise ValueError(f"Expected a Windows executable: {path}")
        stream.seek(0x3C)
        stream.seek(struct.unpack("<I", stream.read(4))[0])
        if stream.read(4) != b"PE\0\0" or struct.unpack("<H", stream.read(2))[0] != PE_MACHINE[arch]:
            raise ValueError(f"Wrong CPU architecture for {path.name}, expected {arch}")


def bundle_node(arch, dest, work, cache):
    filename = f"node-v{NODE}-win-{arch}.zip"
    archive_path = cache / filename if cache else work / filename
    if not archive_path.is_file():
        if cache:
            raise FileNotFoundError(archive_path)
        source = f"https://nodejs.org/dist/v{NODE}/{filename}"
        with urllib.request.urlopen(source, timeout=90) as response, archive_path.open("wb") as out:
            shutil.copyfileobj(response, out)
    if digest(archive_path) != NODE_SHA[arch]:
        raise ValueError(f"Official Node.js archive SHA-256 mismatch: {filename}")
    dest.mkdir()
    with zipfile.ZipFile(archive_path) as archive:
        for name in ("node.exe", "LICENSE"):
            with archive.open(f"node-v{NODE}-win-{arch}/{name}") as source, (dest / name).open("wb") as out:
                shutil.copyfileobj(source, out)
    check_pe(dest / "node.exe", arch)


def copy_gateway(dest, platform, arch, work, cache):
    server = ROOT / "server"
    shutil.copytree(server / "dist" / "src", dest / "dist" / "src")
    ws = server / "node_modules" / "ws"
    version = json.loads((ws / "package.json").read_text())["version"]
    locked = json.loads((server / "package-lock.json").read_text())["packages"]["node_modules/ws"]["version"]
    if version != locked:
        raise ValueError("Unexpected ws version; use npm ci")
    ws_dest = dest / "node_modules" / "ws"
    (ws_dest / "lib").mkdir(parents=True)
    for name in ("LICENSE", "package.json", "index.js", "wrapper.mjs", "browser.js"):
        shutil.copy2(ws / name, ws_dest / name)
    for source in (ws / "lib").glob("*.js"):
        shutil.copy2(source, ws_dest / "lib" / source.name)
    shutil.copy2(server / "config.example.json", dest)
    shutil.copy2(server / "config.http.example.json", dest)
    shutil.copy2(ROOT / "docs" / "deploy.md", dest / "deploy.md")
    launcher = "start.cmd" if platform == "windows" else "start.sh"
    source_launcher = ROOT / "deploy" / "portable" / launcher
    if platform == "windows":
        (dest / launcher).write_bytes(source_launcher.read_text(encoding="ascii").replace("\n", "\r\n").encode("ascii"))
        bundle_node(arch, dest / "runtime", work, cache)
    else:
        shutil.copyfile(source_launcher, dest / launcher)
        (dest / launcher).chmod(0o755)


def package(args):
    platform, arch = args.platform.split("-")
    component = args.component
    if component == "agent" and (platform != "windows" or args.exe is None):
        raise ValueError("Agent package requires Windows target and --exe")
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    basename = f"DeskPing-v{BETA}-candidate-{component}-{args.platform}"
    with tempfile.TemporaryDirectory(prefix="deskping-package-") as temp:
        work = Path(temp)
        dest = work / basename
        dest.mkdir()
        if component == "gateway":
            copy_gateway(dest, platform, arch, work, args.node_cache)
        else:
            check_pe(args.exe, arch)
            shutil.copyfile(args.exe, dest / "DeskPing.exe")
            shutil.copy2(ROOT / "agent" / "config.example.json", dest)
            shutil.copy2(ROOT / "docs" / "team-guide.md", dest)
        shutil.copy2(ROOT / "docs" / "portable-beta.md", dest / "README-portable-beta.md")
        manifest = {
            "version": BETA, "candidate": True, "sourceCommit": commit,
            "component": component, "os": platform, "arch": arch,
            "runtime": (f"Node.js {NODE} (bundled)" if platform == "windows" else "Node.js 22.13+ (system)")
                if component == "gateway" else ".NET Framework 4.8 (system; some Windows 10 versions lack it)",
            "files": {f.relative_to(dest).as_posix(): digest(f)
                      for f in sorted(dest.rglob("*")) if f.is_file()},
        }
        (dest / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        args.output.mkdir(parents=True, exist_ok=True)
        args.output = args.output.resolve()
        if platform == "windows":
            archive = args.output / (basename + ".zip")
            with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as zip_out:
                for file in sorted(dest.rglob("*")):
                    if file.is_file():
                        zip_out.write(file, file.relative_to(work))
        else:
            archive = args.output / (basename + ".tar.gz")
            with tarfile.open(archive, "w:gz") as tar_out:
                tar_out.add(dest, arcname=basename)
        (args.output / (archive.name + ".sha256")).write_text(f"{digest(archive)}  {archive.name}\n", encoding="ascii")
        print(archive)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("component", choices=["gateway", "agent"])
    parser.add_argument("platform", choices=["windows-x86", "windows-x64", "linux-x64"])
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--exe", type=Path)
    parser.add_argument("--node-cache", type=Path, help="Directory containing the pinned upstream ZIPs for offline builds")
    package(parser.parse_args())
