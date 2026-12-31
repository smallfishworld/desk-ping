"""Developer/CI build for the two independent offline configurator pairs."""
import argparse
import base64
import hashlib
import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "agent-native"
ARCH = {"x86": "386", "x64": "amd64"}
BASENAME = "DeskPingNative.exe"
TOOL = "DeskPingConfigurator.exe"

def sha(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()

def resolve_version():
    version_file = ROOT / ".github" / "preview-version"
    if not version_file.exists():
        return "dev"
    raw = version_file.read_text(encoding="utf-8").strip()
    if raw.startswith(("v", "V")) and len(raw) > 1 and raw[1].isdigit():
        raw = raw[1:]
    return raw or "dev"


def build(destination):
    version = resolve_version()
    targets = {}
    for name, arch in ARCH.items():
        out = destination / f"DeskPing-Configurator-{name}"
        out.mkdir(parents=True, exist_ok=True)
        env = dict(os.environ, GOOS="windows", GOARCH=arch, CGO_ENABLED="0")
        for name_ in ("GOFLAGS", "GO386", "GOAMD64"):
            env.pop(name_, None)
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-ldflags",
                        f"-H=windowsgui -s -w -X main.agentVersion={version}",
                        "-o", str(out / BASENAME), "."], cwd=SRC, env=env, check=True)
        targets[name] = out, env

    allow = [f"-X main.compatible{key.upper()}={sha(targets[key][0] / BASENAME)}" for key in ARCH]
    flags = " ".join(allow)
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    for name, (out, env) in targets.items():
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-ldflags", "-H=windowsgui -s -w " + flags,
                        "-o", str(out / TOOL), "./cmd/configurator"], cwd=SRC, env=env, check=True)
        shutil.copyfile(ROOT / "docs" / "portable-configurator.md", out / "README-Configurator.md")
        notices = out / "THIRD-PARTY-NOTICES.txt"
        sections = [entry.name + "\n\n" + entry.read_text(encoding="utf-8") for entry in sorted((SRC / "licenses").glob("*.txt"))]
        notices.write_text("\n\n".join(sections), encoding="utf-8")
        sums = {file: sha(out / file) for file in (TOOL, BASENAME, "README-Configurator.md", notices.name)}
        manifest = {"sourceCommit": commit, "arch": name, "sha256": sums}
        (out / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
        (out / "SHA256SUMS.txt").write_text("".join(f"{digest}  {file}\n" for file, digest in sums.items()), encoding="ascii")
        print(out, sums, flush=True)

    with tempfile.TemporaryDirectory(prefix="DeskPing tool acceptance ") as scratch:
        work = Path(scratch)
        for name, (out, env) in targets.items():
            input_file = out / BASENAME
            new_file = work / f"configured {name}.exe"
            if os.name == "nt":
                tool = [str(out / TOOL)]
            else:
                # CI and Mac build machines use the same CLI path natively for binary format verification.
                tool = ["go", "run", "-mod=readonly", "-ldflags", flags, "./cmd/configurator"]
            args = ["--input", str(input_file), "--output", str(new_file), "--host", "192.168.44.10",
                    "--port", "18443"]
            denied = subprocess.run(tool + args, cwd=SRC, capture_output=True, timeout=60)
            if denied.returncode == 0 or new_file.exists():
                raise ValueError("LAN output accepted without explicit plaintext consent")
            before = sha(input_file)
            subprocess.run(tool + args + ["--allow-plaintext"], cwd=SRC, check=True, timeout=60)
            first = input_file.read_bytes()
            second = new_file.read_bytes()
            label = b"DeskPingNative:OfflineDefaults:3:"
            if len(second) != len(first) or before != sha(input_file) or second == first:
                raise ValueError("Template changed or output not configured")
            marker = first.index(label + b"////////" + b"." * 1024)
            stop = marker + len(label) + 8 + 1024
            if first[:marker] != second[:marker] or first[stop:] != second[stop:]:
                raise ValueError("Binary changed outside its reserved configuration block")
            record = second[marker + len(label):stop]
            count = int(record[:8], 16)
            packed = record[72:72+count]
            configured = json.loads(base64.b64decode(packed + b"=" * (-len(packed) % 4)))
            if configured != {"host": "192.168.44.10", "port": 18443, "durationSec": 60, "sound": False}:
                raise ValueError("Unexpected or legacy fields in HTTP-only output")
            same_before = sha(new_file)
            denied = subprocess.run(tool + args + ["--allow-plaintext"], cwd=SRC, capture_output=True, timeout=60)
            if denied.returncode == 0 or same_before != sha(new_file):
                raise ValueError("Configurator overwrote an existing output")
            # Same exact Windows tool and template also produce discovery-only enrollment.
            # Synthetic public bytes: no network, installation or gateway private key.
            code = "DP1." + base64.urlsafe_b64encode(bytes(range(32))).rstrip(b"=").decode("ascii") + ".49321"
            enrolled_file = work / f"enrolled {name}.exe"
            enrollment = ["--input", str(input_file), "--output", str(enrolled_file), "--port", "18443"]
            denied = subprocess.run(tool + enrollment + ["--allow-plaintext", "--trust-code", code + "0"],
                                    cwd=SRC, capture_output=True, timeout=60)
            if denied.returncode == 0 or enrolled_file.exists():
                raise ValueError("Tool accepted malformed trust code")
            denied = subprocess.run(tool + enrollment + ["--trust-code", code], cwd=SRC, capture_output=True, timeout=60)
            if denied.returncode == 0 or enrolled_file.exists():
                raise ValueError("Enrolled output accepted without plaintext consent")
            subprocess.run(tool + enrollment + ["--allow-plaintext", "--trust-code", code], cwd=SRC, check=True, timeout=60)
            enrolled = enrolled_file.read_bytes()
            if len(enrolled) != len(first) or before != sha(input_file) or first[:marker] != enrolled[:marker] or first[stop:] != enrolled[stop:]:
                raise ValueError("Enrolled output changed bytes outside its v3 slot")
            record = enrolled[marker + len(label):stop]
            count = int(record[:8], 16)
            packed = record[72:72+count]
            decoded = json.loads(base64.b64decode(packed + b"=" * (-len(packed) % 4)))
            if decoded != {"host": "", "port": 18443, "durationSec": 60, "sound": False, "trustCode": code}:
                raise ValueError("Unexpected parameters in discovery-only v3 output")
            print(f"{name}: fixed-region v3 manual and enrolled output; rejects malformed trust, overwrite and missing consent", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    build(parser.parse_args().output.resolve())
