"""Checks passcode.c against databases SQLite itself wrote, and damaged ones."""
import os, random, sqlite3, subprocess, sys, tempfile

cli, keep = sys.argv[1], sys.argv[2]
rng = random.Random(360)
SQL = "CREATE TABLE SystemSettings (Id INTEGER PRIMARY KEY AUTOINCREMENT, Name TEXT COLLATE NOCASE, Value TEXT COLLATE NOCASE, UNIQUE (Name))"


def make(path, code, rows=30, page=1024, stale=()):
    if os.path.exists(path):
        os.remove(path)
    db = sqlite3.connect(path)
    db.execute("pragma page_size=%d" % page)
    db.execute("CREATE TABLE ScanPaths (Id INTEGER PRIMARY KEY, Path TEXT)")
    db.execute(SQL)
    names = ["Setting%d" % i for i in range(rows)]
    for n in names:
        db.execute("INSERT INTO SystemSettings (Name, Value) VALUES (?, ?)", (n, "v" * rng.randrange(60)))
    for old in stale:
        db.execute("INSERT OR REPLACE INTO SystemSettings (Name, Value) VALUES ('PCPasscode', ?)", (str(old),))
        db.commit()
    if code is not None:
        db.execute("INSERT OR REPLACE INTO SystemSettings (Name, Value) VALUES ('PCPasscode', ?)", (str(code),))
    elif stale:
        db.execute("DELETE FROM SystemSettings WHERE Name = 'PCPasscode'")
    db.commit()
    db.close()
    return open(path, "rb").read()


def run(data):
    p = subprocess.run([cli, "passcode"], input=data, capture_output=True, timeout=10)
    assert p.returncode == 0, p
    r, code = p.stdout.split()
    return int(r), int(code)


with tempfile.TemporaryDirectory() as d:
    f = os.path.join(d, "s.db")
    for i in range(150):
        code = rng.randrange(1, 2**32)
        page = rng.choice([512, 1024, 4096])
        # Old values stay behind in free space and must not be accepted.
        assert run(make(f, code, rng.randrange(0, 400), page, [rng.randrange(1, 2**32) for _ in range(3)])) == (1, code)
    assert run(make(f, None)) == (0, 0)
    assert run(make(f, None, 200, 1024, [5, 6])) == (0, 0)
    assert run(make(f, ""))[0] == 0 and run(make(f, 0))[0] == 0
    good = make(f, 123456789, 200)
    for i in range(3000):  # no crash or hang on damage
        bad = bytearray(good)
        for _ in range(rng.randrange(1, 30)):
            bad[rng.randrange(100, len(bad))] = rng.randrange(256)
        run(bytes(bad[: rng.randrange(1, len(bad))] if i % 5 == 0 else bad))
    make(keep, 0x02071013)
print("passcode reader ok")
