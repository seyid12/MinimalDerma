#!/usr/bin/env python3
"""
Generates a spec-compliant Windows AMD64 COFF resource object (.syso) containing
multi-resolution RT_ICON and RT_GROUP_ICON entries from a square PNG logo.
Go automatically links *_windows_amd64.syso files into Windows .exe builds.
"""
import io
import struct
import sys
from pathlib import Path
from PIL import Image, ImageDraw


def make_rounded_ico_bytes(logo_png: Path) -> bytes:
    base = Image.open(logo_png).convert("RGBA")
    # Build clean rounded-square versions at standard Windows icon sizes
    sizes = [16, 32, 48, 256]
    # Pillow writes multi-size ICO when given the largest image and sizes list.
    # Pre-round at 256x256 so every downscaled size keeps smooth anti-aliased corners.
    img256 = base.resize((256, 256), Image.Resampling.LANCZOS)
    mask = Image.new("L", (256, 256), 0)
    draw = ImageDraw.Draw(mask)
    draw.rounded_rectangle([(0, 0), (255, 255)], radius=52, fill=255)
    rounded = Image.new("RGBA", (256, 256), (0, 0, 0, 0))
    rounded.paste(img256, (0, 0), mask)

    buf = io.BytesIO()
    rounded.save(buf, format="ICO", sizes=[(s, s) for s in sizes])
    return buf.getvalue()


def parse_ico(ico_bytes: bytes):
    reserved, img_type, count = struct.unpack_from("<HHH", ico_bytes, 0)
    if reserved != 0 or img_type != 1 or count == 0:
        raise ValueError("Invalid ICO header")
    entries = []
    pos = 6
    for idx in range(count):
        w, h, color_cnt, res, planes, bit_cnt, bytes_in_res, img_off = struct.unpack_from(
            "<BBBBHHII", ico_bytes, pos
        )
        pos += 16
        payload = ico_bytes[img_off : img_off + bytes_in_res]
        entries.append(
            {
                "id": idx + 1,
                "w": w,
                "h": h,
                "color_cnt": color_cnt,
                "res": res,
                "planes": planes if planes else 1,
                "bit_cnt": bit_cnt if bit_cnt else 32,
                "payload": payload,
            }
        )
    return entries


def build_group_icon_data(entries) -> bytes:
    # GRPICONDIR: 6 bytes header + 14 bytes per GRPICONDIRENTRY
    out = bytearray(struct.pack("<HHH", 0, 1, len(entries)))
    for e in entries:
        out += struct.pack(
            "<BBBBHHIH",
            e["w"],
            e["h"],
            e["color_cnt"],
            e["res"],
            e["planes"],
            e["bit_cnt"],
            len(e["payload"]),
            e["id"],
        )
    return bytes(out)


def build_rsrc_syso_amd64(ico_bytes: bytes) -> bytes:
    entries = parse_ico(ico_bytes)
    group_data = build_group_icon_data(entries)

    # Resource tree layout (all offsets relative to start of .rsrc section):
    # Level 1 (Type): root dir -> 2 entries: RT_ICON (3), RT_GROUP_ICON (14)
    # Level 2 (Name/ID):
    #   - RT_ICON dir -> N entries (id 1..N)
    #   - RT_GROUP_ICON dir -> 1 entry (id 1)
    # Level 3 (Language 0x0409):
    #   - N lang dirs for RT_ICON + 1 lang dir for RT_GROUP_ICON
    # Data Entries (IMAGE_RESOURCE_DATA_ENTRY, 16 bytes each): N + 1
    # Raw Data blobs (4-byte aligned): N icon payloads + 1 group_data

    def dir_size(num_entries: int) -> int:
        return 16 + num_entries * 8

    n = len(entries)
    off = 0

    root_off = off
    off += dir_size(2)

    rt_icon_dir_off = off
    off += dir_size(n)

    rt_group_dir_off = off
    off += dir_size(1)

    icon_lang_offs = []
    for _ in range(n):
        icon_lang_offs.append(off)
        off += dir_size(1)

    group_lang_off = off
    off += dir_size(1)

    icon_data_entry_offs = []
    for _ in range(n):
        icon_data_entry_offs.append(off)
        off += 16

    group_data_entry_off = off
    off += 16

    # Align raw payloads to 4 bytes
    def align4(x: int) -> int:
        return (x + 3) & ~3

    off = align4(off)
    icon_payload_offs = []
    for e in entries:
        icon_payload_offs.append(off)
        off = align4(off + len(e["payload"]))

    group_payload_off = off
    off = align4(off + len(group_data))
    total_rsrc_size = off

    rsrc = bytearray(total_rsrc_size)
    relocs = []  # list of VirtualAddress offsets inside .rsrc requiring IMAGE_REL_AMD64_ADDR32NB

    def write_dir(offset: int, id_entries):
        # IMAGE_RESOURCE_DIRECTORY: Characteristics, TimeDateStamp, Major, Minor, NumberOfNamed, NumberOfId
        struct.pack_into("<IIHHHH", rsrc, offset, 0, 0, 0, 0, 0, len(id_entries))
        p = offset + 16
        for res_id, target, is_subdir in id_entries:
            val = target | (0x80000000 if is_subdir else 0)
            struct.pack_into("<II", rsrc, p, res_id, val)
            p += 8

    # Level 1: Root (RT_ICON=3, RT_GROUP_ICON=14)
    write_dir(root_off, [(3, rt_icon_dir_off, True), (14, rt_group_dir_off, True)])

    # Level 2: RT_ICON -> IDs 1..N; RT_GROUP_ICON -> ID 1
    write_dir(rt_icon_dir_off, [(entries[i]["id"], icon_lang_offs[i], True) for i in range(n)])
    write_dir(rt_group_dir_off, [(1, group_lang_off, True)])

    # Level 3: Language (0x0409 = en-US) -> Data Entries
    for i in range(n):
        write_dir(icon_lang_offs[i], [(0x0409, icon_data_entry_offs[i], False)])
    write_dir(group_lang_off, [(0x0409, group_data_entry_off, False)])

    # Data Entries + Relocations (IMAGE_REL_AMD64_ADDR32NB = 3)
    for i, e in enumerate(entries):
        de_off = icon_data_entry_offs[i]
        p_off = icon_payload_offs[i]
        struct.pack_into("<IIII", rsrc, de_off, p_off, len(e["payload"]), 0, 0)
        relocs.append(de_off)
        rsrc[p_off : p_off + len(e["payload"])] = e["payload"]

    struct.pack_into("<IIII", rsrc, group_data_entry_off, group_payload_off, len(group_data), 0, 0)
    relocs.append(group_data_entry_off)
    rsrc[group_payload_off : group_payload_off + len(group_data)] = group_data

    # Assemble COFF object file (AMD64)
    ptr_raw_data = 20 + 40
    ptr_relocs = ptr_raw_data + len(rsrc)
    reloc_bytes = bytearray()
    for r_va in relocs:
        # IMAGE_RELOCATION: VirtualAddress (4), SymbolTableIndex (4), Type (2)
        # Symbol 0 = .rsrc section symbol; Type 3 = IMAGE_REL_AMD64_ADDR32NB
        reloc_bytes += struct.pack("<IIH", r_va, 0, 3)

    ptr_symtab = ptr_relocs + len(reloc_bytes)
    coff_header = struct.pack(
        "<HHIIIHH",
        0x8664,      # Machine: IMAGE_FILE_MACHINE_AMD64
        1,           # NumberOfSections
        0,           # TimeDateStamp
        ptr_symtab,  # PointerToSymbolTable
        1,           # NumberOfSymbols
        0,           # SizeOfOptionalHeader
        0,           # Characteristics
    )
    sec_header = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,                  # VirtualSize
        0,                  # VirtualAddress
        len(rsrc),          # SizeOfRawData
        ptr_raw_data,       # PointerToRawData
        ptr_relocs,         # PointerToRelocations
        0,                  # PointerToLinenumbers
        len(relocs),        # NumberOfRelocations
        0,                  # NumberOfLinenumbers
        0x40000040,         # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )
    # Symbol 0: .rsrc static section symbol (18 bytes) + empty string table (4 bytes)
    sym_entry = struct.pack("<8sIhHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)
    str_table = struct.pack("<I", 4)

    return bytes(coff_header + sec_header + rsrc + reloc_bytes + sym_entry + str_table)


def main():
    if len(sys.argv) != 3:
        print(f"Usage: {sys.argv[0]} <logo.png> <out_windows_amd64.syso>", file=sys.stderr)
        sys.exit(1)
    logo_path = Path(sys.argv[1])
    out_path = Path(sys.argv[2])
    ico_bytes = make_rounded_ico_bytes(logo_path)
    syso_bytes = build_rsrc_syso_amd64(ico_bytes)
    out_path.write_bytes(syso_bytes)
    print(f"Generated {out_path} ({len(syso_bytes)} bytes, {len(parse_ico(ico_bytes))} icon sizes)")


if __name__ == "__main__":
    main()
