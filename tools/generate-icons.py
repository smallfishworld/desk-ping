#!/usr/bin/env python3
"""Generate DeskPing SVG, multi-size ICO, and Windows COFF .syso resource files
(icon + Common Controls v6 / DPI-aware manifest) with zero external dependencies."""

import math
import struct
import zlib
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

DESKPING_SVG = """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
  <defs>
    <linearGradient id="bg" x1="6" y1="4" x2="58" y2="60" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#2563EB"/>
      <stop offset="100%" stop-color="#0EA5E9"/>
    </linearGradient>
    <linearGradient id="bell" x1="20" y1="14" x2="44" y2="48" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#FFFFFF"/>
      <stop offset="100%" stop-color="#E0F2FE"/>
    </linearGradient>
  </defs>
  <rect x="4" y="4" width="56" height="56" rx="14" fill="url(#bg)"/>
  <rect x="4.75" y="4.75" width="54.5" height="54.5" rx="13.25" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
  <path d="M32 15.5c-6.9 0-12.5 5.6-12.5 12.5v7.8l-3.1 4.4a1.6 1.6 0 0 0 1.3 2.5h28.6a1.6 1.6 0 0 0 1.3-2.5l-3.1-4.4V28c0-6.9-5.6-12.5-12.5-12.5Z" fill="url(#bell)"/>
  <path d="M27.2 45.2a4.9 4.9 0 0 0 9.6 0" stroke="#FFFFFF" stroke-width="3.2" stroke-linecap="round"/>
  <circle cx="46.5" cy="17.5" r="5.5" fill="#38BDF8" stroke="#FFFFFF" stroke-width="2.2"/>
</svg>
"""

MANIFEST_XML = """<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity version="1.0.0.0" processorArchitecture="*" name="DeskPing.NativeClient" type="win32"/>
  <description>DeskPing Desktop Notification Client</description>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0"
        processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware>
    </windowsSettings>
  </application>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
</assembly>
"""


def clamp(v: float, lo: float = 0.0, hi: float = 1.0) -> float:
    return lo if v < lo else (hi if v > hi else v)


def blend(dst, src):
    sa = src[3] / 255.0
    da = dst[3] / 255.0
    oa = sa + da * (1.0 - sa)
    if oa <= 1e-6:
        return (0, 0, 0, 0)
    r = (src[0] * sa + dst[0] * da * (1.0 - sa)) / oa
    g = (src[1] * sa + dst[1] * da * (1.0 - sa)) / oa
    b = (src[2] * sa + dst[2] * da * (1.0 - sa)) / oa
    return (int(round(r)), int(round(g)), int(round(b)), int(round(oa * 255.0)))


def sd_rounded_box(px, py, cx, cy, hx, hy, r):
    dx = abs(px - cx) - (hx - r)
    dy = abs(py - cy) - (hy - r)
    return math.hypot(max(dx, 0.0), max(dy, 0.0)) + min(max(dx, dy), 0.0) - r


def sd_circle(px, py, cx, cy, r):
    return math.hypot(px - cx, py - cy) - r


def sd_bell(x, y):
    # Normalized 0..64 coordinate space
    # Dome: upper circle centered at (32, 28) radius 12.2
    d_dome = sd_circle(x, y, 32.0, 27.5, 12.0)
    # Body rectangle from y=27.5 to y=37.5, half-width 12.0
    d_body = sd_rounded_box(x, y, 32.0, 32.5, 12.0, 5.5, 1.5)
    # Flared skirt trapezoid/rounded base from y=36 to y=42.5, half-width 15.8
    t = clamp((y - 35.0) / 7.2)
    skirt_hw = 12.0 + t * 4.2
    d_skirt = sd_rounded_box(x, y, 32.0, 39.2, skirt_hw, 3.2, 2.0)
    d = min(d_dome, d_body, d_skirt)
    # Top stem knob
    d_knob = sd_circle(x, y, 32.0, 14.5, 2.3)
    return min(d, d_knob)


def render_icon_rgba(size: int) -> bytes:
    """Render a crisp supersampled RGBA icon."""
    ss = 3 if size <= 48 else 2
    out = bytearray(size * size * 4)
    for py in range(size):
        for px in range(size):
            r_acc = g_acc = b_acc = a_acc = 0.0
            for sy in range(ss):
                for sx in range(ss):
                    u = (px + (sx + 0.5) / ss) * 64.0 / size
                    v = (py + (sy + 0.5) / ss) * 64.0 / size

                    col = (0, 0, 0, 0)
                    # Rounded square background
                    d_bg = sd_rounded_box(u, v, 32.0, 32.0, 28.0, 28.0, 14.0)
                    if d_bg < 1.0:
                        cov = clamp(0.5 - d_bg)
                        grad = clamp((u + v - 8.0) / 104.0)
                        br = int(37 * (1 - grad) + 14 * grad)
                        bg = int(99 * (1 - grad) + 165 * grad)
                        bb = int(235 * (1 - grad) + 233 * grad)
                        col = blend(col, (br, bg, bb, int(cov * 255)))
                        # Subtle inner highlight border
                        if -2.2 < d_bg < -0.4:
                            col = blend(col, (255, 255, 255, int(cov * 48)))

                    # Bell silhouette
                    d_b = sd_bell(u, v)
                    if d_b < 1.0:
                        cov = clamp(0.5 - d_b)
                        gt = clamp((v - 15.0) / 30.0)
                        cr = int(255 * (1 - gt) + 224 * gt)
                        cg = int(255 * (1 - gt) + 242 * gt)
                        cb = int(255 * (1 - gt) + 254 * gt)
                        col = blend(col, (cr, cg, cb, int(cov * 255)))

                    # Clapper
                    d_cl = sd_circle(u, v, 32.0, 45.8, 4.3)
                    if d_cl < 1.0 and v >= 43.2:
                        cov = clamp(0.5 - d_cl)
                        col = blend(col, (255, 255, 255, int(cov * 245)))

                    # Notification ping dot (top right)
                    d_dot_ring = sd_circle(u, v, 46.5, 17.5, 7.0)
                    if d_dot_ring < 1.0:
                        cov = clamp(0.5 - d_dot_ring)
                        col = blend(col, (255, 255, 255, int(cov * 255)))
                    d_dot = sd_circle(u, v, 46.5, 17.5, 5.0)
                    if d_dot < 1.0:
                        cov = clamp(0.5 - d_dot)
                        col = blend(col, (56, 189, 248, int(cov * 255)))

                    # Premultiplied accumulation
                    a = col[3] / 255.0
                    r_acc += col[0] * a
                    g_acc += col[1] * a
                    b_acc += col[2] * a
                    a_acc += a

            n = ss * ss
            a_avg = a_acc / n
            idx = (py * size + px) * 4
            if a_avg > 1e-6:
                out[idx] = int(clamp(r_acc / a_acc, 0, 255))
                out[idx + 1] = int(clamp(g_acc / a_acc, 0, 255))
                out[idx + 2] = int(clamp(b_acc / a_acc, 0, 255))
                out[idx + 3] = int(clamp(a_avg * 255.0, 0, 255))
    return bytes(out)


def encode_png(width: int, height: int, rgba: bytes) -> bytes:
    def chunk(tag: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    raw = bytearray()
    stride = width * 4
    for y in range(height):
        raw.append(0)
        raw.extend(rgba[y * stride : (y + 1) * stride])
    ihdr = struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(bytes(raw), 9)) + chunk(b"IEND", b"")


def encode_ico(sizes=(16, 32, 48, 256)) -> tuple[bytes, list[tuple[int, bytes]]]:
    images = []
    for sz in sizes:
        png = encode_png(sz, sz, render_icon_rgba(sz))
        images.append((sz, png))
    header = struct.pack("<HHH", 0, 1, len(images))
    offset = 6 + 16 * len(images)
    entries = bytearray()
    payload = bytearray()
    for sz, png in images:
        dim = 0 if sz >= 256 else sz
        entries.extend(struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(png), offset))
        payload.extend(png)
        offset += len(png)
    return header + bytes(entries) + bytes(payload), images


def build_group_icon(images: list[tuple[int, bytes]]) -> bytes:
    out = bytearray(struct.pack("<HHH", 0, 1, len(images)))
    for idx, (sz, png) in enumerate(images, start=1):
        dim = 0 if sz >= 256 else sz
        out.extend(struct.pack("<BBBBHHIH", dim, dim, 0, 0, 1, 32, len(png), idx))
    return bytes(out)


def _align4(buf: bytearray):
    while len(buf) % 4 != 0:
        buf.append(0)


def _version_block(key: str, w_type: int, value: bytes, w_value_len: int, children: list[bytes]) -> bytes:
    buf = bytearray(struct.pack("<HHH", 0, w_value_len, w_type))
    buf.extend((key + "\0").encode("utf-16-le"))
    _align4(buf)
    if value:
        buf.extend(value)
        if children:
            _align4(buf)
    for idx, child in enumerate(children):
        buf.extend(child)
        if idx + 1 < len(children):
            _align4(buf)
    struct.pack_into("<H", buf, 0, len(buf))
    return bytes(buf)


def build_version_info(file_desc: str, product_name: str, orig_filename: str, version=(0, 1, 0, 10)) -> bytes:
    """Build a Win32 VS_VERSION_INFO (RT_VERSION) UTF-16LE resource block."""
    v0, v1, v2, v3 = version
    ver_str = f"{v0}.{v1}.{v2}.{v3}"
    prod_str = f"{v0}.{v1}.{v2}"
    strings = [
        ("CompanyName", "DeskPing"),
        ("FileDescription", file_desc),
        ("FileVersion", ver_str),
        ("InternalName", orig_filename.removesuffix(".exe")),
        ("OriginalFilename", orig_filename),
        ("ProductName", product_name),
        ("ProductVersion", prod_str),
    ]
    string_nodes = []
    for k, v in strings:
        v_bytes = (v + "\0").encode("utf-16-le")
        string_nodes.append(_version_block(k, 1, v_bytes, len(v_bytes) // 2, []))
    string_table = _version_block("040904B0", 1, b"", 0, string_nodes)
    string_file_info = _version_block("StringFileInfo", 1, b"", 0, [string_table])
    trans_val = struct.pack("<HH", 0x0409, 0x04B0)
    var_node = _version_block("Translation", 0, trans_val, len(trans_val), [])
    var_file_info = _version_block("VarFileInfo", 1, b"", 0, [var_node])
    ver_ms = (v0 << 16) | v1
    ver_ls = (v2 << 16) | v3
    fixed = struct.pack(
        "<13I",
        0xFEEF04BD,
        0x00010000,
        ver_ms,
        ver_ls,
        ver_ms,
        ver_ls,
        0x3F,
        0,
        0x00040004,
        1,
        0,
        0,
        0,
    )
    return _version_block("VS_VERSION_INFO", 0, fixed, len(fixed), [string_file_info, var_file_info])


def build_rsrc_coff(machine: int, images: list[tuple[int, bytes]], manifest: bytes, version_info: bytes) -> bytes:
    """Build a valid Windows COFF .syso file containing .rsrc section with
    RT_ICON (3), RT_GROUP_ICON (14), RT_VERSION (16), and RT_MANIFEST (24)."""
    # Resource tree: type_id -> name_id -> lang_id (0x0409) -> data_bytes
    tree: dict[int, dict[int, dict[int, bytes]]] = {
        3: {i: {0x0409: png} for i, (_, png) in enumerate(images, start=1)},
        14: {1: {0x0409: build_group_icon(images)}},
        16: {1: {0x0409: version_info}},
        24: {1: {0x0409: manifest}},
    }

    # Layout .rsrc section:
    # 1. Root directory table + entries
    # 2. Type directory tables + entries
    # 3. Name directory tables + entries
    # 4. Data entries (IMAGE_RESOURCE_DATA_ENTRY)
    # 5. Raw data payloads (4-byte aligned)
    sorted_types = sorted(tree.keys())
    root_size = 16 + 8 * len(sorted_types)

    type_dirs_offset = root_size
    type_dir_offsets = {}
    cur = type_dirs_offset
    for tid in sorted_types:
        type_dir_offsets[tid] = cur
        cur += 16 + 8 * len(tree[tid])

    name_dir_offsets = {}
    for tid in sorted_types:
        for nid in sorted(tree[tid].keys()):
            name_dir_offsets[(tid, nid)] = cur
            cur += 16 + 8 * len(tree[tid][nid])

    data_entry_offsets = {}
    data_list = []
    for tid in sorted_types:
        for nid in sorted(tree[tid].keys()):
            for lid in sorted(tree[tid][nid].keys()):
                data_entry_offsets[(tid, nid, lid)] = cur
                data_list.append((tid, nid, lid, tree[tid][nid][lid]))
                cur += 16

    # Align payload start to 4 bytes
    while cur % 4 != 0:
        cur += 1
    payload_offsets = {}
    for tid, nid, lid, raw in data_list:
        payload_offsets[(tid, nid, lid)] = cur
        cur += len(raw)
        while cur % 4 != 0:
            cur += 1

    rsrc = bytearray()

    def write_dir(entries: list[tuple[int, int]]):
        rsrc.extend(struct.pack("<IIHHHH", 0, 0, 0, 0, 0, len(entries)))
        for key, off in entries:
            rsrc.extend(struct.pack("<II", key, off))

    # Root dir
    write_dir([(tid, 0x80000000 | type_dir_offsets[tid]) for tid in sorted_types])
    # Type dirs
    for tid in sorted_types:
        write_dir([(nid, 0x80000000 | name_dir_offsets[(tid, nid)]) for nid in sorted(tree[tid].keys())])
    # Name dirs
    for tid in sorted_types:
        for nid in sorted(tree[tid].keys()):
            write_dir([(lid, data_entry_offsets[(tid, nid, lid)]) for lid in sorted(tree[tid][nid].keys())])

    # Data entries (OffsetToData is RVA relative to section; we emit IMAGE_REL_*_ADDR32NB relocations)
    relocations = []
    reloc_type = 0x0003 if machine == 0x8664 else 0x0007  # AMD64_ADDR32NB / I386_DIR32NB
    for tid, nid, lid, raw in data_list:
        entry_off = len(rsrc)
        relocations.append((entry_off, 0, reloc_type))
        rsrc.extend(struct.pack("<IIII", payload_offsets[(tid, nid, lid)], len(raw), 0, 0))

    while len(rsrc) % 4 != 0:
        rsrc.append(0)
    for _, _, _, raw in data_list:
        rsrc.extend(raw)
        while len(rsrc) % 4 != 0:
            rsrc.append(0)

    # COFF header (20 bytes) + 1 section header (40 bytes) + section data + relocs + symbol table + string table
    sec_raw_ptr = 20 + 40
    reloc_ptr = sec_raw_ptr + len(rsrc)
    sym_ptr = reloc_ptr + 10 * len(relocations)

    coff_hdr = struct.pack("<HHIIIHH", machine, 1, 0, sym_ptr, 1, 0, 0)
    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,
        0,
        len(rsrc),
        sec_raw_ptr,
        reloc_ptr,
        0,
        len(relocations),
        0,
        0x40000040,  # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )
    reloc_bytes = b"".join(struct.pack("<IIH", va, sym, rtype) for va, sym, rtype in relocations)
    # Single section symbol ".rsrc"
    sym_entry = struct.pack("<8sIHHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)
    str_table = struct.pack("<I", 4)
    return coff_hdr + sec_hdr + bytes(rsrc) + reloc_bytes + sym_entry + str_table


def main():
    assets = ROOT / "assets"
    assets.mkdir(exist_ok=True)
    (assets / "deskping.svg").write_text(DESKPING_SVG, encoding="utf-8")
    ico_bytes, images = encode_ico((16, 32, 48, 256))
    (assets / "deskping.ico").write_bytes(ico_bytes)

    # Also embed ICO as base64 in server/src/icon.ts for serving /favicon.ico and /favicon.svg
    import base64

    icon_ts = (
        "// Generated by tools/generate-icons.py — do not edit manually.\n"
        f"export const DESKPING_SVG = {DESKPING_SVG!r};\n"
        f"export const DESKPING_ICO = Buffer.from({base64.b64encode(ico_bytes).decode('ascii')!r}, 'base64');\n"
    )
    (ROOT / "server" / "src" / "icon.ts").write_text(icon_ts, encoding="utf-8")

    manifest_bytes = MANIFEST_XML.encode("utf-8")
    targets = [
        (ROOT / "agent-native", build_version_info("DeskPing", "DeskPing", "DeskPingNative.exe")),
        (ROOT / "agent-native" / "cmd" / "configurator", build_version_info("DeskPing Configurator", "DeskPing", "DeskPingConfigurator.exe")),
    ]
    for target, version_bytes in targets:
        target_manifest = manifest_bytes
        if target == ROOT / "agent-native":
            target_manifest = MANIFEST_XML.replace(">true</dpiAware>", ">true/pm</dpiAware>\n      <dpiAwareness xmlns=\"http://schemas.microsoft.com/SMI/2016/WindowsSettings\">PerMonitorV2, PerMonitor</dpiAwareness>").encode("utf-8")
        (target / "rsrc_windows_amd64.syso").write_bytes(build_rsrc_coff(0x8664, images, target_manifest, version_bytes))
        (target / "rsrc_windows_386.syso").write_bytes(build_rsrc_coff(0x014C, images, target_manifest, version_bytes))
    print(f"Generated SVG ({len(DESKPING_SVG)} B), ICO ({len(ico_bytes)} B), icon.ts, and 4 Windows .syso files.")


if __name__ == "__main__":
    main()
