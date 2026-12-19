"""Print independent Stage 5 record fixtures; never modify test files."""

import argparse
import os
import struct
import zlib


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kind", type=int, choices=(0, 1),
                        default=os.environ.get("KIND") or "0",
                        help="0 = put, 1 = tombstone (default: 0)")
    parser.add_argument("--key", default=os.environ.get("KEY"),
                        help="key as UTF-8 text (or KEY environment variable)")
    parser.add_argument("--value", default=os.environ.get("VALUE", ""),
                        help="value as UTF-8 text (default: empty)")
    args = parser.parse_args()
    # argparse does not apply choices validation to environment-backed defaults.
    if args.kind not in (0, 1):
        parser.error("kind must be 0 (put) or 1 (tombstone)")
    if not args.key:
        parser.error("a nonempty --key or KEY is required")

    key = args.key.encode("utf-8")
    value = args.value.encode("utf-8")
    if len(key) > 0xFFFFFFFF or len(value) > 0xFFFFFFFF:
        parser.error("key and value lengths must fit uint32")
    if args.kind == 1 and value:
        parser.error("a tombstone must have an empty value")

    body = struct.pack(">BII", args.kind, len(key), len(value)) + key + value
    checksum = zlib.crc32(body)
    encoded = struct.pack(">I", checksum) + body

    print(f"// CRC32: 0x{checksum:08x}")
    print(f"// Key: {len(key)} bytes; value: {len(value)} bytes; total: {len(encoded)} bytes")
    print("[]byte{")
    print("    " + ", ".join(f"0x{x:02x}" for x in encoded[:4]) + ", // CRC32")
    print(f"    {args.kind}, // kind")
    for start, label in ((5, "key length"), (9, "value length")):
        print("    " + ", ".join(str(x) for x in encoded[start:start + 4])
              + f", // {label}")
    for start in range(13, len(encoded), 12):
        print("    " + ", ".join(f"0x{x:02x}" for x in encoded[start:start + 12]) + ",")
    print("}")


if __name__ == "__main__":
    main()
