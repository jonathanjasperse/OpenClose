"""Extract the four British voices and pre-tokenize the British lexicon at build time."""
from pathlib import Path
import re
import struct
import sys
import tarfile

archive, output = map(Path, sys.argv[1:])
output.mkdir(parents=True, exist_ok=True)
needed = {"model.int8.onnx", "tokens.txt", "voices.bin", "lexicon-gb-en.txt", "LICENSE"}
files = {}
with tarfile.open(archive, "r|bz2") as tar:
    for entry in tar:
        name = Path(entry.name).name
        if name in needed and entry.isfile():
            files[name] = tar.extractfile(entry).read()
if files.keys() != needed:
    raise ValueError("Missing Kokoro files")
(output / "LICENSE").write_bytes(files["LICENSE"])
(output / "kokoro.onnx").write_bytes(files["model.int8.onnx"])
stride = 510 * 256 * 4
with (output / "british.bin").open("wb") as out:
    for index, name in enumerate(["george", "fable", "daniel", "lewis"]):
        sid = [26, 25, 24, 27][index]
        if f"{sid}->bm_{name}".encode() not in files["model.int8.onnx"]:
            raise ValueError("Unexpected voice order")
        out.write(files["voices.bin"][sid * stride:(sid + 1) * stride])

# Fixed-width offsets allow direct binary search inside the APK. No Java
# dictionary objects or per-launch parsing of 190k pronunciation strings.
tokens = {s: int(i) for line in files["tokens.txt"].decode().splitlines()
          for s, i in [line.rsplit(" ", 1)]}
assert [tokens[c] for c in ";:,.!? "] == [1, 2, 3, 4, 5, 6, 16]
entries = {}
for line in files["lexicon-gb-en.txt"].decode().splitlines():
    word, *sounds = line.split()
    if not re.fullmatch("[a-z']+", word):
        continue
    ids = bytes(tokens[s] for s in sounds if s in tokens)
    if ids:
        entries[word] = ids
entries["openclose"] = entries["open"] + bytes([16]) + entries["close"][:-1] + bytes([tokens["z"]])
entries["tailscale"] = entries["tail"] + bytes([16]) + entries["scale"]
entries["kokoro"] = bytes(tokens[s] for s in "k ˈ Q k ə ɹ Q".split())
entries["ai"] = entries["a"] + entries["i"]
assert all(c in entries for c in "abcdefghijklmnopqrstuvwxyz")
offsets = bytearray()
records = bytearray()
for key, value in sorted(entries.items()):
    offsets += struct.pack("<I", len(records))
    records += key.encode("ascii") + b"\0" + value + b"\0"
(output / "dictionary.bin").write_bytes(struct.pack("<I", len(entries)) + offsets + records)

