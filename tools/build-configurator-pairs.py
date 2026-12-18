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

def build(destination):
    targets = {}
    for name, arch in ARCH.items():
        out = destination / f"DeskPing-Configurator-{name}"
        out.mkdir(parents=True, exist_ok=True)
        env = dict(os.environ, GOOS="windows", GOARCH=arch, CGO_ENABLED="0")
        for name_ in ("GOFLAGS", "GO386", "GOAMD64"):
            env.pop(name_, None)
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-ldflags", "-H=windowsgui",
                        "-o", str(out / BASENAME), "."], cwd=SRC, env=env, check=True)
        targets[name] = out, env

    allow = [f"-X main.compatible{key.upper()}={sha(targets[key][0] / BASENAME)}" for key in ARCH]
    flags = " ".join(allow)
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    for name, (out, env) in targets.items():
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-ldflags", "-H=windowsgui " + flags,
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
            args = ["--input", str(input_file), "--output", str(new_file), "--host", "127.0.0.1",
                    "--port", "18443", "--fingerprint", "a" * 64, "--manage"]
            before = sha(input_file)
            subprocess.run(tool + args, cwd=SRC, check=True, timeout=60)
            first = input_file.read_bytes()
            second = new_file.read_bytes()
            label = b"DeskPingNative:OfflineDefaults:1:"
            if len(second) != len(first) or before != sha(input_file) or second == first:
                raise ValueError("Template changed or output not configured")
            marker = first.index(label + b"////////" + b"." * 1024)
            stop = marker + len(label) + 8 + 1024
            if first[:marker] != second[:marker] or first[stop:] != second[stop:]:
                raise ValueError("Binary changed outside its reserved configuration block")
            same_before = sha(new_file)
            denied = subprocess.run(tool + args, cwd=SRC, capture_output=True, timeout=60)
            if denied.returncode == 0 or same_before != sha(new_file):
                raise ValueError("Configurator overwrote an existing output")
            lab_file = work / f"plain lab {name}.exe"
            lab_args = ["--input", str(input_file), "--output", str(lab_file), "--host", "192.168.44.10",
                        "--port", "18443", "--transport", "http"]
            denied = subprocess.run(tool + lab_args, cwd=SRC, capture_output=True, timeout=60)
            if denied.returncode == 0 or lab_file.exists():
                raise ValueError("HTTP mode accepted without explicit consent")
            subprocess.run(tool + lab_args + ["--allow-plaintext"], cwd=SRC, check=True, timeout=60)
            lab = lab_file.read_bytes()
            if first[:marker] != lab[:marker] or first[stop:] != lab[stop:] or lab == second:
                raise ValueError("Invalid HTTP configuration")
            record = lab[marker + len(label):stop]
            count = int(record[:8], 16)
            packed = record[72:72+count]
            configured = json.loads(base64.b64decode(packed + b"=" * (-len(packed) % 4)))
            if (configured["transport"], configured["host"], configured["fingerprint"]) != ("http", "192.168.44.10", ""):
                raise ValueError("HTTP LAN output did not embed the private gateway without fingerprint")
            print(f"{name}: fixed-region HTTPS and opt-in HTTP LAN, refuses overwrite and insecure mode without consent", flush=True)

if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    build(parser.parse_args().output.resolve())
